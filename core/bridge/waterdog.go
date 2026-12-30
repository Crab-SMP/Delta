package bridge

import (
	"context"
	"crypto/ecdsa"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sandertv/go-raknet"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Delta for WaterdogPE (cmd/waterdog-plugin, started by the plugin jar in waterdog/): every Java
// player's Bedrock client logs into the proxy on this machine, and the proxy's plugin lets that
// login in without Xbox Live because it carries a claim only this Delta can make.
//
// The claim is one more field of the login's client data: a JSON document with the identity and the
// login's own key, and an HMAC-SHA256 of it with the secret the plugin made for this run and gave
// to the core on its stdin. The plugin checks the HMAC, the time, that the claim is new, that it
// names the identity of the login it came in and, over NetherNet, that its key is the key that
// opened the connection (the proxy checks that this is the login's key). It takes the claim out of
// the client data before the proxy forwards it, so it never reaches a server behind the proxy.
//
// The identity is OnlineIdentity's, the same as in Delta's other forms. The login rewrite is the one
// for a login Beacon signs (beacon.go), with this process as the signer.

// waterdogClaimField is the client data field the claim travels in (Claim.FIELD in the plugin).
const waterdogClaimField = "DeltaClaim"

// rakNetSignedPrefix starts a target reached over RakNet with the login rewritten to carry the
// claim, for a proxy whose listener is RakNet only.
const rakNetSignedPrefix = "raknet-signed:"

// waterdogLoginGap spaces the players' logins: they all come from this machine's address, which the
// proxy limits to a few logins at a time (login_throttle). The plugin gives a slot back as soon as
// it has checked a login, so only logins still on their way count.
const waterdogLoginGap = 400 * time.Millisecond

// waterdogClaim is what the claim says (the plugin's Claim reads these names).
type waterdogClaim struct {
	Key          string `json:"k"` // the login's public key, base64 DER
	XUID         string `json:"x"`
	Name         string `json:"n"`
	UUID         string `json:"u"`
	SelfSignedID string `json:"s"`
	Host         string `json:"h"` // the address the Java player typed
	Address      string `json:"a"` // the Java player's IP
	Time         int64  `json:"t"` // unix seconds
	Nonce        string `json:"j"`
}

// signClaim is "<base64url JSON>.<base64url HMAC-SHA256 of the first part>".
func signClaim(secret []byte, c waterdogClaim) (string, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	data := base64.RawURLEncoding.EncodeToString(b)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(data))
	return data + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// WaterdogIdentity is the provider for Delta as a WaterdogPE plugin.
type WaterdogIdentity struct {
	// Secret is the run's claim secret, shared with the proxy's plugin.
	Secret []byte
	// Namespace keys the derived XUID and UUID, as OnlineIdentity's. Zero uses the default.
	Namespace uuid.UUID

	gate *loginGate
}

// NewWaterdogIdentity is the provider with its logins spaced.
func NewWaterdogIdentity(secret []byte, ns uuid.UUID) WaterdogIdentity {
	return WaterdogIdentity{Secret: secret, Namespace: ns, gate: &loginGate{gap: waterdogLoginGap}}
}

// BedrockLogin builds the derived identity's login with the claim added at dial time.
func (w WaterdogIdentity) BedrockLogin(ctx context.Context, j JavaPlayer) (*BedrockLogin, error) {
	if len(w.Secret) == 0 {
		return nil, errors.New("no claim secret")
	}
	bl, err := OnlineIdentity{Namespace: w.Namespace}.BedrockLogin(ctx, j)
	if err != nil {
		return nil, err
	}
	bl.trustSecret = ""
	ssid, address := bl.selfSignedID, addressIP(j.Address)
	host, _, _ := strings.Cut(j.Host, "\x00") // Forge's marker
	sign := func(_ context.Context, r SignRequest) (SignResult, error) {
		nonce := make([]byte, 16)
		if _, err := rand.Read(nonce); err != nil {
			return SignResult{}, err
		}
		claim, err := signClaim(w.Secret, waterdogClaim{Key: r.IdentityPublicKey, XUID: r.XUID, Name: r.Name, UUID: r.Identity,
			SelfSignedID: ssid, Host: strings.TrimSuffix(host, "."), Address: address, Time: time.Now().Unix(), Nonce: hex.EncodeToString(nonce)})
		if err != nil {
			return SignResult{}, err
		}
		v, err := json.Marshal(claim)
		return SignResult{Forwarding: "beacon", Field: waterdogClaimField, Claim: v}, err
	}
	bl.endgate = &endgateLogin{sign: sign, Address: address}
	bl.dialGate = w.gate.wait
	bl.proxyScreens = true
	return bl, nil
}

// proxyScreenSettle is how long after the last of WaterdogPE's own dimension changes the loading
// screen is reported.
const proxyScreenSettle = time.Second

// proxyScreen reports a loading screen for a dimension change that names none. WaterdogPE switches
// servers with changes of its own, and the new server ignores the player's clicks until it hears
// of a loading screen, as a Bedrock client reports one. Sent at once it reaches the server before
// the proxy has finished the switch, and the server kicks: so it goes when no further change has
// followed. p.mu is held.
func (p *Player) proxyScreen(r *Remote) {
	w := p.world
	p.after(proxyScreenSettle, "proxy loading screen", func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.rem != r || p.world != w {
			return
		}
		r.write(&packet.ServerBoundLoadingScreen{Type: packet.LoadingScreenTypeStart})
		r.write(&packet.ServerBoundLoadingScreen{Type: packet.LoadingScreenTypeEnd})
	})
}

// loginGate lets one dial start every gap.
type loginGate struct {
	mu   sync.Mutex
	gap  time.Duration
	next time.Time
}

func (g *loginGate) wait(ctx context.Context) error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	now := time.Now()
	at := g.next
	if at.Before(now) {
		at = now
	}
	g.next = at.Add(g.gap)
	g.mu.Unlock()
	select {
	case <-time.After(at.Sub(now)):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// rakNetSignedNetwork is RakNet with the login rewritten, as signedTCP is for TCP (tcpsigned.go).
const rakNetSignedNetwork = "delta-raknet-signed"

func init() {
	minecraft.RegisterNetwork(rakNetSignedNetwork, func(l *slog.Logger) minecraft.Network { return signedRakNet{log: l} })
}

type signedRakNet struct{ log *slog.Logger }

func (n signedRakNet) dialer() raknet.Dialer {
	log := n.log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return raknet.Dialer{ErrorLog: log.With("net origin", "raknet")}
}

// DialContext is not how a signed login dials (DialContextIdentity has the login's key).
func (n signedRakNet) DialContext(ctx context.Context, address string) (net.Conn, error) {
	return n.dialer().DialContext(ctx, address)
}

// DialContextIdentity dials RakNet; with a claim to add in ctx, the login request is swapped for
// the one with the claim on its way out.
func (n signedRakNet) DialContextIdentity(ctx context.Context, address, _ string, key *ecdsa.PrivateKey) (net.Conn, error) {
	c, err := n.dialer().DialContext(ctx, address)
	if err != nil {
		return nil, err
	}
	e := endgateFrom(ctx)
	if e == nil || e.sign == nil {
		_ = c.Close()
		return nil, fmt.Errorf("raknet: no signed login for %s", address)
	}
	return &signedRakNetConn{Conn: c, e: e, key: key}, nil
}

func (n signedRakNet) PingContext(ctx context.Context, address string) ([]byte, error) {
	return n.dialer().PingContext(ctx, address)
}

// Listen is not supported: the bridge only dials.
func (signedRakNet) Listen(string) (minecraft.NetworkListener, error) {
	return nil, errors.New("raknet-signed: listen not supported")
}

// signedRakNetConn keeps the RakNet connection's own methods, which gophertunnel looks for.
type signedRakNetConn struct {
	*raknet.Conn
	e    *endgateLogin
	key  *ecdsa.PrivateKey
	mu   sync.Mutex
	done bool
}

func (c *signedRakNetConn) Write(b []byte) (int, error) {
	c.mu.Lock()
	if !c.done {
		out, found, err := rewriteLoginBatch(b, tcpBatchHeader, func(req []byte) ([]byte, error) {
			return signedRequest(c.e, req, c.key)
		})
		if err != nil {
			c.mu.Unlock()
			return 0, fmt.Errorf("signed login: %w", err)
		}
		if found {
			c.done = true
			c.mu.Unlock()
			if _, err := c.Conn.Write(out); err != nil {
				return 0, err
			}
			return len(b), nil
		}
	}
	c.mu.Unlock()
	return c.Conn.Write(b)
}
