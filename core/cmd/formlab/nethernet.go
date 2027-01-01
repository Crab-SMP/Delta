package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"strconv"

	"github.com/df-mc/go-nethernet"
	"github.com/pion/ice/v4"
	"github.com/sandertv/gophertunnel/minecraft"
)

// registerBench registers the network formlab's own server listens on: NetherNet, signaled over HTTP on
// addr (TCP; put TLS in front of it for a player who adds the server by address) with every player's data
// on the UDP port of the same number. The game does not join a RakNet server by address any more.
func registerBench(addr, keyFile string) (string, error) {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}
	port, err := strconv.Atoi(p)
	if err != nil {
		return "", fmt.Errorf("port %q: %w", p, err)
	}
	// Loopback candidates too: Delta dials this server with those only.
	mux, err := ice.NewMultiUDPMuxFromPort(port, ice.UDPMuxFromPortWithNetworks(ice.NetworkTypeUDP4), ice.UDPMuxFromPortWithLoopback())
	if err != nil {
		return "", fmt.Errorf("udp port %d: %w", port, err)
	}
	settings := nethernet.NewSettingEngine()
	settings.SetIncludeLoopbackCandidate(true)
	settings.SetICEUDPMux(mux)
	// The identity key is kept, so the game does not see a new server after each restart.
	key, err := benchKey(keyFile)
	if err != nil {
		return "", err
	}
	const id = "formlab-nethernet"
	minecraft.RegisterNetwork(id, func(l *slog.Logger) minecraft.Network {
		return minecraft.NetherNet{Log: l, ListenConfig: nethernet.ListenConfig{
			SettingEngine:     &settings,
			DisableTrickleICE: true, // HTTP signaling is one request and one answer
			IssueServerIdentity: func(context.Context) (*nethernet.Identity, error) {
				return nethernet.ServerIdentity(key, "self")
			},
		}}
	})
	return id, nil
}

func benchKey(file string) (*ecdsa.PrivateKey, error) {
	b, err := os.ReadFile(file)
	if err == nil {
		return x509.ParseECPrivateKey(b)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return nil, err
	}
	if b, err = x509.MarshalECPrivateKey(key); err != nil {
		return nil, err
	}
	return key, os.WriteFile(file, b, 0o600)
}
