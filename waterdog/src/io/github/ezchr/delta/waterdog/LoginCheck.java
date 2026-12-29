package io.github.ezchr.delta.waterdog;

import com.google.gson.JsonElement;
import com.google.gson.JsonObject;
import dev.waterdog.waterdogpe.ProxyServer;
import dev.waterdog.waterdogpe.event.defaults.PlayerAuthenticatedEvent;
import dev.waterdog.waterdogpe.event.defaults.PreClientDataSetEvent;
import dev.waterdog.waterdogpe.network.connection.peer.BedrockServerSession;
import dev.waterdog.waterdogpe.network.protocol.user.LoginData;
import dev.waterdog.waterdogpe.security.ConnectionThrottle;
import io.netty.channel.Channel;
import org.apache.logging.log4j.Logger;
import org.cloudburstmc.netty.channel.nethernet.NetherNetChildChannel;
import org.cloudburstmc.netty.util.nethernet.IdentityPublicKey;
import org.cloudburstmc.netty.util.nethernet.PlayerInfo;
import org.cloudburstmc.netty.util.nethernet.TransportIdentityBinding;
import org.cloudburstmc.protocol.bedrock.util.EncryptionUtils;

import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.NetworkInterface;
import java.net.SocketException;
import java.util.Arrays;

/**
 * Who may log in while the proxy is not itself demanding Xbox Live: Xbox players, and Delta's own
 * Java players, known by the claim in their login (Claim). Everyone else is refused, and so is
 * anyone whose check fails in any way.
 *
 * <p>WaterdogPE fires PreClientDataSetEvent and then PlayerAuthenticatedEvent for a login, on one
 * thread: the claim is checked (and taken out of the client data) in the first, and the login is let
 * through or refused in the second.
 */
final class LoginCheck {
    private final ProxyServer proxy;
    private final Logger logger;
    private final Claim.Verifier verifier;
    /** Whether Delta reaches the proxy over NetherNet (else RakNet), and the address it dials. */
    private final boolean netherNet;
    private final InetAddress dialled;
    private final int port;
    /** The client data of the login on this thread whose claim passed. */
    private final ThreadLocal<JsonObject> passed = new ThreadLocal<>();

    LoginCheck(ProxyServer proxy, Logger logger, byte[] secret, boolean netherNet, InetAddress dialled, int port) {
        this.proxy = proxy;
        this.logger = logger;
        this.verifier = new Claim.Verifier(secret);
        this.netherNet = netherNet;
        this.dialled = dialled;
        this.port = port;
    }

    /** At the LOWEST priority: the login's own values, before other plugins change them. */
    void onClientData(PreClientDataSetEvent event) {
        this.passed.remove();
        JsonObject data = event.getClientData();
        // Never forwarded to a server, whoever sent it.
        JsonElement field = data.remove(Claim.FIELD);
        if (field == null) {
            return;
        }
        try {
            if (!(event.getConnection() instanceof BedrockServerSession session)) {
                throw new Claim.Refused("not on a player's connection");
            }
            Claim claim = this.verifier.check(field.getAsString(), event.getXuid(), event.getDisplayName(),
                    data.get("SelfSignedId").getAsString(), System.currentTimeMillis() / 1000);
            checkConnection(session, claim);
            // The identity Delta gives this player in its other forms: the proxy takes a UUID from
            // the XUID instead.
            event.setUuid(claim.uuid);
            forward(data, claim);
            release(session);
            this.passed.set(data);
        } catch (Exception e) {
            this.logger.warn("refused a login that claims to be Delta's ({} from {}): {}",
                    event.getDisplayName(), event.getConnection().getSocketAddress(), e.getMessage());
        }
    }

    /** At the HIGHEST priority, so that no other plugin takes the refusal back. */
    void onAuthenticated(PlayerAuthenticatedEvent event) {
        boolean allowed = false;
        try {
            JsonObject verified = this.passed.get();
            this.passed.remove();
            LoginData login = event.getLoginData();
            allowed = login.isXboxAuthed() || (verified != null && verified == login.getClientData());
            if (!allowed) {
                this.logger.info("refused {} from {}: not signed in to Xbox Live", login.getDisplayName(), event.getAddress());
            }
        } catch (Throwable t) {
            this.logger.error("the login check failed, login refused", t);
        }
        if (!allowed) {
            event.setCancelReason("disconnectionScreen.notAuthenticated");
            event.setCancelled(true);
        }
    }

    /** The claim is only good on the kind of connection Delta makes, and only for its holder. */
    private void checkConnection(BedrockServerSession session, Claim claim) throws Exception {
        boolean overNetherNet = session.getPeer().getChannel() instanceof NetherNetChildChannel;
        if (overNetherNet != this.netherNet) {
            throw new Claim.Refused("came over " + (overNetherNet ? "NetherNet" : "RakNet") + ", Delta does not connect that way");
        }
        if (overNetherNet) {
            // The proxy has already checked that the key which opened this connection is the
            // login's: the claim has to be for that key.
            Channel channel = session.getPeer().getChannel();
            PlayerInfo opened = channel.attr(NetherNetChildChannel.PLAYER_INFO).get();
            if (TransportIdentityBinding.state(channel) != TransportIdentityBinding.State.ACCEPTED || opened == null
                    || !Arrays.equals(IdentityPublicKey.canonical(opened.clientPublicKey()),
                            IdentityPublicKey.canonical(EncryptionUtils.parseKey(claim.key)))) {
                throw new Claim.Refused("the claim is for another login key");
            }
        } else if (!(session.getSocketAddress() instanceof InetSocketAddress from) || !local(from.getAddress())) {
            // RakNet shows a plugin no login key: the claim's one use and its age bound it, and Delta
            // runs on this machine.
            throw new Claim.Refused("came from another machine");
        }
    }

    private static boolean local(InetAddress address) throws SocketException {
        return address.isLoopbackAddress() || NetworkInterface.getByInetAddress(address) != null;
    }

    /** What the servers behind the proxy, and its forced hosts, should see of a Java player. */
    private void forward(JsonObject data, Claim claim) {
        if (!claim.host.isEmpty()) {
            // The address the player typed picks a forced host, as a Bedrock player's does.
            String host = claim.host.contains(":") ? "[" + claim.host + "]" : claim.host;
            data.addProperty("ServerAddress", host + ":" + this.port);
        }
        if (this.proxy.getConfiguration().useLoginExtras() && !claim.address.isEmpty()) {
            data.addProperty("Waterdog_IP", claim.address);
        }
    }

    /**
     * Every Java player comes from this machine, which the proxy lets make only a few connections and
     * logins at once: a checked one is taken off that count.
     */
    private void release(BedrockServerSession session) {
        ConnectionThrottle logins = this.proxy.getSecurityManager().getLoginThrottle();
        ConnectionThrottle connections = this.proxy.getSecurityManager().getConnectionThrottle();
        if (!(session.getSocketAddress() instanceof InetSocketAddress from)) {
            return;
        }
        if (logins != null) {
            logins.unthrottle(from.getAddress());
        }
        if (connections != null) {
            // NetherNet counts the connection when its offer arrives, from the address dialled.
            connections.unthrottle(this.netherNet ? this.dialled : from.getAddress());
        }
    }
}
