package bridge

// A dial signed in with a Microsoft account (bedbridge) joins someone's server as the person, so
// what the connection says before the login is what the game says:
//   - the 'a=identity' in the offer carries the account's multiplayer token. A self-signed one is
//     what a tool without an account sends, and servers' proxies refuse it;
//   - the game asks GET /v1/join before it posts its offer, with its headers in its order (gameHTTP);
//   - the game takes HTTPS when the server speaks it, with the hello of Windows' own TLS;
//   - the ICE credentials have libwebrtc's lengths (go-nethernet's SettingEngine option).

import (
	"context"
	"crypto/ecdsa"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/df-mc/go-nethernet"
	"github.com/df-mc/go-nethernet/endpoint"
	"github.com/pion/webrtc/v4"
	utls "github.com/refraction-networking/utls"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// gamePlatform is the build platform the game names in GET /v1/join on Windows.
const gamePlatform = 8

// windowsHello is the TLS hello of the game's HTTP library on Windows (Schannel), as 1.26.70 sends
// it: TLS 1.2 at most, no ALPN, these suites, groups and extensions in this order.
func windowsHello() *utls.ClientHelloSpec {
	return &utls.ClientHelloSpec{
		TLSVersMin: utls.VersionTLS10,
		TLSVersMax: utls.VersionTLS12,
		CipherSuites: []uint16{0xc02c, 0xc02b, 0xc030, 0xc02f, 0xc024, 0xc023, 0xc028, 0xc027,
			0xc00a, 0xc009, 0xc014, 0xc013, 0x009d, 0x009c, 0x003d, 0x003c, 0x0035, 0x002f},
		CompressionMethods: []byte{0},
		Extensions: []utls.TLSExtension{
			&utls.SNIExtension{},
			&utls.StatusRequestExtension{},
			&utls.SupportedCurvesExtension{Curves: []utls.CurveID{utls.X25519, utls.CurveP256, utls.CurveP384}},
			&utls.SupportedPointsExtension{SupportedPoints: []byte{0}},
			&utls.SignatureAlgorithmsExtension{SupportedSignatureAlgorithms: []utls.SignatureScheme{
				0x0804, 0x0805, 0x0806, 0x0401, 0x0501, 0x0201, 0x0403, 0x0503, 0x0203, 0x0202, 0x0601, 0x0603}},
			&utls.SessionTicketExtension{},
			&utls.ExtendedMasterSecretExtension{},
			&utls.RenegotiationInfoExtension{Renegotiation: utls.RenegotiateOnceAsClient},
		},
	}
}

// dialWindowsTLS dials addr and shakes hands as the game does, with the usual certificate checks.
func dialWindowsTLS(ctx context.Context, network, addr string) (net.Conn, error) {
	raw, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	c := utls.UClient(raw, &utls.Config{ServerName: host}, utls.HelloCustom)
	if err = c.ApplyPreset(windowsHello()); err == nil {
		err = c.HandshakeContext(ctx)
	}
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	return c, nil
}

func (n loopbackNetherNet) dialSignedIn(ctx context.Context, address, token string, key *ecdsa.PrivateKey) (net.Conn, error) {
	log := n.log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	client := &http.Client{Transport: gameHTTP{}, Timeout: 15 * time.Second}
	signaling := endpoint.ClientConfig{
		HTTPClient: client,
		Logger:     log,
		ClientInfo: endpoint.ClientInfo{Version: protocol.CurrentVersion, Protocol: protocol.CurrentProtocol, Platform: gamePlatform},
	}.New()

	// probe sends the game's GET: any answer means the server speaks that scheme.
	probe := func(base string) bool {
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		req, err := signaling.ProbeRequest(pctx, base)
		if err != nil {
			return false
		}
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		_ = resp.Body.Close()
		return true
	}
	if rest, plain := strings.CutPrefix(address, "http://"); plain && probe("https://"+rest) {
		address = "https://" + rest
	} else {
		probe(address)
	}

	// As loopbackWebRTC, with fresh credentials of the game's lengths for each connection.
	settings := nethernet.NewSettingEngine()
	settings.SetIncludeLoopbackCandidate(true)
	settings.SetIPFilter(localCandidateIP)
	settings.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeUDP6})

	conn, err := minecraft.NetherNet{
		Signaling: signaling,
		Dialer: nethernet.Dialer{
			Log:                     log.With("transport", "nethernet"),
			SettingEngine:           &settings,
			DisableTrickleICE:       true,
			AllowIdentitylessServer: true,
		},
	}.DialContextIdentity(ctx, address, token, key)
	if err != nil {
		return nil, fmt.Errorf("signed-in dial: %w", netherNetError(address, err))
	}
	return conn, nil
}
