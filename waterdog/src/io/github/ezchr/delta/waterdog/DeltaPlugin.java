package io.github.ezchr.delta.waterdog;

import com.google.gson.JsonObject;
import dev.waterdog.waterdogpe.event.EventPriority;
import dev.waterdog.waterdogpe.event.defaults.PlayerAuthenticatedEvent;
import dev.waterdog.waterdogpe.event.defaults.PreClientDataSetEvent;
import dev.waterdog.waterdogpe.event.defaults.ProxyStartEvent;
import dev.waterdog.waterdogpe.network.nethernet.NetherNetProperties;
import dev.waterdog.waterdogpe.plugin.Plugin;
import dev.waterdog.waterdogpe.utils.config.proxy.ProxyConfig;

import java.io.IOException;
import java.io.InputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.URL;
import java.net.URLConnection;
import java.net.UnknownHostException;
import java.security.SecureRandom;
import java.util.HexFormat;
import java.util.Map;

/**
 * Delta for WaterdogPE: Java Edition players on this proxy. The plugin runs Delta's core next to
 * the proxy and lets the core's logins, and otherwise only Xbox players, in.
 */
public final class DeltaPlugin extends Plugin {
    private Core core;
    /** The proxy's online_mode as configured, to give it back on disable. */
    private Boolean onlineMode;

    @Override
    public void onEnable() {
        loadConfig();
        ProxyConfig proxy = getProxy().getConfiguration();
        Listener listener = listener(proxy);
        if (listener == null) {
            getLogger().error("Delta cannot reach this proxy: with listener.transport: nethernet its "
                    + "nethernet.signaling.mode has to be builtin or hybrid. Java players cannot join.");
            return;
        }
        byte[] secret = new byte[32];
        new SecureRandom().nextBytes(secret);
        LoginCheck check = new LoginCheck(getProxy(), getLogger(), secret, listener.netherNet, listener.address, listener.port);
        getProxy().getEventManager().subscribe(PreClientDataSetEvent.class, check::onClientData, EventPriority.LOWEST);
        getProxy().getEventManager().subscribe(PlayerAuthenticatedEvent.class, check::onAuthenticated, EventPriority.HIGHEST);

        this.core = new Core(getLogger(), getDataFolder().toPath(), this::resource);
        // After the proxy's listeners are open, which the core connects to.
        getProxy().getEventManager().subscribe(ProxyStartEvent.class, event -> start(secret, listener));
    }

    private void start(byte[] secret, Listener listener) {
        ProxyConfig proxy = getProxy().getConfiguration();
        try {
            this.core.extract();
            // The login check is in place (onEnable), so the proxy may now take logins without
            // Xbox Live: Delta's own. Set in memory only, config.yml is not written.
            if (proxy.isOnlineMode()) {
                this.onlineMode = true;
                proxy.setOnlineMode(false);
                getLogger().info("online_mode is now off for this run and Delta checks the logins itself: "
                        + "Xbox players and Delta's Java players only. Leave online_mode: true in config.yml.");
            } else {
                getLogger().warn("Set online_mode: true in the proxy's config.yml. Delta switches it off itself once "
                        + "its login check is in place; left false, the proxy takes any name whenever Delta does not load.");
            }
            // Outside of online mode the proxy does not check who signed the client data: over RakNet
            // only the encryption still proves that a player holds the key of the login they sent.
            if (proxy.getTransport().raknet() && !proxy.isUpstreamEncryption()) {
                getLogger().warn("Set upstream_encryption: true in the proxy's config.yml: without it, a login "
                        + "stolen from an Xbox player can be used on this proxy over RakNet.");
            }
            this.core.start(settings(secret, listener));
        } catch (IOException e) {
            getLogger().error("Delta could not start: {}", e.getMessage());
        }
    }

    @Override
    public void onDisable() {
        if (this.core != null) {
            this.core.stop();
        }
        if (this.onlineMode != null) {
            getProxy().getConfiguration().setOnlineMode(this.onlineMode);
        }
    }

    /** Where the core connects: the proxy's own listener, on this machine. */
    private record Listener(boolean netherNet, InetAddress address, int port) {
    }

    private Listener listener(ProxyConfig proxy) {
        InetSocketAddress bind = proxy.getBindAddress();
        InetAddress address;
        boolean loopbackOnly;
        try {
            // The configured host may still be a name (the proxy does not resolve it).
            address = InetAddress.getByName(bind.getHostString());
            loopbackOnly = address.isLoopbackAddress();
            if (address.isAnyLocalAddress()) {
                address = InetAddress.getByName("127.0.0.1");
            }
        } catch (UnknownHostException e) {
            getLogger().error("listener.host {} is not an address", bind.getHostString());
            return null;
        }
        ProxyConfig.Transport transport = proxy.getTransport();
        boolean signaling = proxy.getNetherNetSettings().getSignaling().getMode().builtin();
        // NetherNet, the game's own transport now, when the listener offers it. A listener on
        // loopback only is reached over RakNet: Delta's NetherNet does not use loopback.
        if (transport.nethernet() && signaling && !(loopbackOnly && transport.raknet())) {
            int port = NetherNetProperties.SIGNALING_PORT > 0 ? NetherNetProperties.SIGNALING_PORT : bind.getPort();
            return new Listener(true, address, port);
        }
        return transport.raknet() ? new Listener(false, address, bind.getPort()) : null;
    }

    private JsonObject settings(byte[] secret, Listener listener) {
        ProxyConfig proxy = getProxy().getConfiguration();
        String host = listener.address.getHostAddress();
        if (host.contains(":")) {
            host = "[" + host + "]";
        }
        JsonObject s = new JsonObject();
        s.addProperty("listen", value("java.listen", "0.0.0.0:25565"));
        s.addProperty("motd", value("java.motd", "A Bedrock server, open to Java Edition"));
        s.addProperty("max_players", proxy.getMaxPlayerCount());
        s.addProperty("target", (listener.netherNet ? "nethernet:" : "raknet-signed:") + host + ":" + listener.port);
        s.addProperty("secret", HexFormat.of().formatHex(secret));
        s.addProperty("data_dir", getDataFolder().getAbsolutePath());
        s.addProperty("debug", Boolean.parseBoolean(value("debug", "false")));
        JsonObject options = new JsonObject();
        if (getConfig().get("options") instanceof Map<?, ?> set) {
            set.forEach((k, v) -> options.addProperty(String.valueOf(k), String.valueOf(v)));
        }
        options.addProperty("account_mode", value("java.account_mode", "online"));
        options.addProperty("packs", Boolean.parseBoolean(value("packs.enabled", "true")) ? "on" : "off");
        if (!value("packs.listen", "").isEmpty()) {
            options.addProperty("pack_listen", value("packs.listen", ""));
        }
        if (!value("packs.url", "").isEmpty()) {
            options.addProperty("pack_url", value("packs.url", ""));
        }
        if (this.core.helper() != null) {
            options.addProperty("jsonui_helper", this.core.helper().toString());
        }
        s.add("options", options);
        return s;
    }

    private String value(String key, String fallback) {
        Object v = getConfig().get(key);
        return v == null ? fallback : v.toString().trim();
    }

    /** A file of this jar, or null. (Plugin.getResourceFile leaves the jar open.) */
    private InputStream resource(String name) {
        URL url = getClass().getClassLoader().getResource(name);
        if (url == null) {
            return null;
        }
        try {
            URLConnection connection = url.openConnection();
            connection.setUseCaches(false);
            return connection.getInputStream();
        } catch (IOException e) {
            getLogger().error("could not read {} from the jar", name, e);
            return null;
        }
    }
}
