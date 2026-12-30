package io.github.ezchr.delta.waterdog;

import com.google.gson.JsonObject;
import com.google.gson.JsonParser;

import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;
import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.MessageDigest;
import java.util.Base64;
import java.util.HashMap;
import java.util.Map;
import java.util.UUID;

/**
 * The claim Delta's core puts in a Java player's login (core/bridge/waterdog.go):
 * {@code base64url(JSON).base64url(HMAC-SHA256(secret, first part))}.
 */
final class Claim {
    /** The client data field the claim travels in. */
    static final String FIELD = "DeltaClaim";
    /** How old or how far ahead a claim may be. Core and proxy share one clock. */
    static final long WINDOW_SECONDS = 30;

    final String key;
    final String xuid;
    final String name;
    final UUID uuid;
    final String selfSignedId;
    /** The address the Java player typed, and the Java player's IP. */
    final String host;
    final String address;

    private Claim(JsonObject o) {
        this.key = o.get("k").getAsString();
        this.xuid = o.get("x").getAsString();
        this.name = o.get("n").getAsString();
        this.uuid = UUID.fromString(o.get("u").getAsString());
        this.selfSignedId = o.get("s").getAsString();
        this.host = o.get("h").getAsString();
        this.address = o.get("a").getAsString();
    }

    /** Why a claim is not accepted. */
    static final class Refused extends Exception {
        private static final long serialVersionUID = 1L;

        Refused(String why) {
            super(why);
        }
    }

    /** Checks claims made with one secret. Each is good once. */
    static final class Verifier {
        private final byte[] secret;
        private final Map<String, Long> used = new HashMap<>(); // nonce -> when it may be forgotten

        Verifier(byte[] secret) {
            this.secret = secret.clone();
        }

        /**
         * The claim in {@code text} when it is genuine, fresh, unused and names the identity of the
         * login it came in: its XUID, name and SelfSignedId.
         */
        synchronized Claim check(String text, String xuid, String name, String selfSignedId, long now) throws Refused {
            int dot = text == null ? -1 : text.indexOf('.');
            if (dot < 0) {
                throw new Refused("not a claim");
            }
            String data = text.substring(0, dot);
            Claim claim;
            long time;
            String nonce;
            try {
                byte[] mac = Base64.getUrlDecoder().decode(text.substring(dot + 1));
                if (!MessageDigest.isEqual(mac, hmac(this.secret, data))) {
                    throw new Refused("not made with this run's secret");
                }
                JsonObject o = JsonParser.parseString(new String(Base64.getUrlDecoder().decode(data), StandardCharsets.UTF_8)).getAsJsonObject();
                claim = new Claim(o);
                time = o.get("t").getAsLong();
                nonce = o.get("j").getAsString();
            } catch (RuntimeException e) {
                throw new Refused("unreadable");
            }
            if (Math.abs(now - time) > WINDOW_SECONDS) {
                throw new Refused("too old or from the future");
            }
            if (claim.xuid.isEmpty() || !claim.xuid.equals(xuid) || !claim.name.equals(name) || !claim.selfSignedId.equals(selfSignedId)) {
                throw new Refused("made for another identity");
            }
            this.used.values().removeIf(until -> until < now);
            if (this.used.putIfAbsent(nonce, time + 2 * WINDOW_SECONDS) != null) {
                throw new Refused("used before");
            }
            return claim;
        }
    }

    static byte[] hmac(byte[] secret, String data) {
        try {
            Mac mac = Mac.getInstance("HmacSHA256");
            mac.init(new SecretKeySpec(secret, "HmacSHA256"));
            return mac.doFinal(data.getBytes(StandardCharsets.US_ASCII));
        } catch (GeneralSecurityException e) {
            throw new IllegalStateException(e);
        }
    }
}
