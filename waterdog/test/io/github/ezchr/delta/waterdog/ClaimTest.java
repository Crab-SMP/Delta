package io.github.ezchr.delta.waterdog;

import java.nio.charset.StandardCharsets;

/** The claim check, run by build-waterdog.sh: a claim is accepted once, from the core, fresh. */
public final class ClaimTest {
    private static final byte[] SECRET = "0123456789abcdef0123456789abcdef".getBytes(StandardCharsets.US_ASCII);
    private static final long NOW = 1700000000;
    /** Made by the core: TestWaterdogClaimVector in core/bridge/waterdog_test.go. */
    private static final String CLAIM = "eyJrIjoia2V5IiwieCI6IjI1MzUwMDAwMDAwMDAwMDEiLCJuIjoiQWxpY2UiLCJ1IjoiMDAwMDAwMDAtMDAwMC01MDAwLTgwMDAtMDAwMDAwMDAwMDAxIiwicyI6InNzaWQiLCJoIjoicGxheS5leGFtcGxlLmNvbSIsImEiOiIyMDMuMC4xMTMuOSIsInQiOjE3MDAwMDAwMDAsImoiOiIwMDExMjIzMzQ0NTU2Njc3ODg5OWFhYmJjY2RkZWVmZiJ9.isRwMprFHlRjYYA9RnjWIpaxiZ0_Y9sV7UBEPudIuv4";

    public static void main(String[] args) throws Exception {
        Claim.Verifier verifier = new Claim.Verifier(SECRET);
        Claim claim = verifier.check(CLAIM, "2535000000000001", "Alice", "ssid", NOW + 5);
        expect(claim.host.equals("play.example.com") && claim.address.equals("203.0.113.9") && claim.key.equals("key"), "values");
        refused(verifier, CLAIM, "2535000000000001", "Alice", "ssid", NOW + 6, "used before");

        refused(new Claim.Verifier("another secret, 32 bytes long...".getBytes(StandardCharsets.US_ASCII)),
                CLAIM, "2535000000000001", "Alice", "ssid", NOW, "secret");
        refused(new Claim.Verifier(SECRET), CLAIM, "2535000000000001", "Alice", "ssid", NOW + 31, "too old");
        refused(new Claim.Verifier(SECRET), CLAIM, "2535000000000001", "Alice", "ssid", NOW - 31, "too old");
        refused(new Claim.Verifier(SECRET), CLAIM, "2535000000000002", "Alice", "ssid", NOW, "another identity");
        refused(new Claim.Verifier(SECRET), CLAIM, "2535000000000001", "Admin", "ssid", NOW, "another identity");
        refused(new Claim.Verifier(SECRET), CLAIM, "2535000000000001", "Alice", "other", NOW, "another identity");
        // One changed byte of the claim or of its HMAC.
        refused(new Claim.Verifier(SECRET), "f" + CLAIM.substring(1), "2535000000000001", "Alice", "ssid", NOW, "secret");
        refused(new Claim.Verifier(SECRET), CLAIM.substring(0, CLAIM.length() - 2) + "AA", "2535000000000001", "Alice", "ssid", NOW, "secret");
        for (String junk : new String[] {null, "", ".", "a", "a.b", "!!!.???", CLAIM.substring(0, CLAIM.indexOf('.') + 1)}) {
            refused(new Claim.Verifier(SECRET), junk, "2535000000000001", "Alice", "ssid", NOW, "");
        }
        System.out.println("ClaimTest: ok");
    }

    private static void refused(Claim.Verifier verifier, String text, String xuid, String name, String ssid, long now, String why) {
        try {
            verifier.check(text, xuid, name, ssid, now);
        } catch (Claim.Refused e) {
            expect(e.getMessage().contains(why), "refused as '" + e.getMessage() + "', expected '" + why + "'");
            return;
        }
        throw new AssertionError("accepted: " + text + " (expected " + why + ")");
    }

    private static void expect(boolean ok, String what) {
        if (!ok) {
            throw new AssertionError(what);
        }
    }
}
