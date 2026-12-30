package bridge

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
)

// The vector the plugin's ClaimTest checks (waterdog/test): both sides must agree on it.
func TestWaterdogClaimVector(t *testing.T) {
	got, err := signClaim([]byte("0123456789abcdef0123456789abcdef"), waterdogClaim{Key: "key", XUID: "2535000000000001",
		Name: "Alice", UUID: "00000000-0000-5000-8000-000000000001", SelfSignedID: "ssid", Host: "play.example.com",
		Address: "203.0.113.9", Time: 1700000000, Nonce: "00112233445566778899aabbccddeeff"})
	if err != nil {
		t.Fatal(err)
	}
	const want = "eyJrIjoia2V5IiwieCI6IjI1MzUwMDAwMDAwMDAwMDEiLCJuIjoiQWxpY2UiLCJ1IjoiMDAwMDAwMDAtMDAwMC01MDAwLTgwMDAtMDAwMDAwMDAwMDAxIiwicyI6InNzaWQiLCJoIjoicGxheS5leGFtcGxlLmNvbSIsImEiOiIyMDMuMC4xMTMuOSIsInQiOjE3MDAwMDAwMDAsImoiOiIwMDExMjIzMzQ0NTU2Njc3ODg5OWFhYmJjY2RkZWVmZiJ9."
	if !strings.HasPrefix(got, want) {
		t.Fatalf("claim = %s", got)
	}
	t.Log(got)
}

// The login as it leaves for the proxy: the derived identity, and the claim in the client data,
// which stays signed with the login's own key.
func TestWaterdogLogin(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	javaUUID := uuid.MustParse("069a79f4-44e9-4726-a5be-fca90e38aaf5")
	j := JavaPlayer{Name: "Steve", UUID: javaUUID, Address: "203.0.113.9:51234", Host: "play.example.com.\x00FML"}
	bl, err := NewWaterdogIdentity(secret, uuid.Nil).BedrockLogin(context.Background(), j)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := OnlineIdentity{}.BedrockLogin(context.Background(), j)
	if bl.IdentityData != other.IdentityData || bl.selfSignedID != other.selfSignedID || bl.trustSecret != "" {
		t.Fatalf("not the identity of Delta's other forms: %+v", bl.IdentityData)
	}
	key, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	offline := login.EncodeOffline(bl.IdentityData, login.ClientData{SelfSignedID: bl.selfSignedID, ThirdPartyName: "Steve"}, key, false)
	out, err := signedRequest(bl.endgate, offline, key)
	if err != nil {
		t.Fatal(err)
	}
	_, clientData, err := splitLoginRequest(out)
	if err != nil {
		t.Fatal(err)
	}
	var cd map[string]any
	if err := jwtPayload(string(clientData), &cd); err != nil {
		t.Fatal(err)
	}
	if cd["SelfSignedId"] != bl.selfSignedID {
		t.Fatalf("SelfSignedId = %v", cd["SelfSignedId"])
	}
	data, mac, _ := strings.Cut(cd[waterdogClaimField].(string), ".")
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(data))
	if base64.RawURLEncoding.EncodeToString(h.Sum(nil)) != mac {
		t.Fatal("bad HMAC")
	}
	raw, err := base64.RawURLEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	var c waterdogClaim
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if c.Key != login.MarshalPublicKey(&key.PublicKey) || c.XUID != bl.IdentityData.XUID || c.Name != "Steve" ||
		c.UUID != bl.IdentityData.Identity || c.SelfSignedID != bl.selfSignedID || c.Host != "play.example.com" ||
		c.Address != "203.0.113.9" || time.Since(time.Unix(c.Time, 0)) > time.Minute || len(c.Nonce) != 32 {
		t.Fatalf("claim = %+v", c)
	}
}

func TestLoginGateSpacesDials(t *testing.T) {
	g := &loginGate{gap: 50 * time.Millisecond}
	start := time.Now()
	for range 3 {
		if err := g.wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 100*time.Millisecond {
		t.Fatalf("three dials in %v", d)
	}
}
