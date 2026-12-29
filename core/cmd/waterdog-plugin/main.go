// Command waterdog-plugin is the core of Delta for WaterdogPE: the plugin jar (waterdog/) puts it in
// the proxy's plugins/delta/bin folder, starts it with the proxy and stops it with it. Java players
// join its Java port, and each one logs into the proxy on this machine as a Bedrock client, with a
// claim the jar's login check accepts (bridge/waterdog.go).
//
// It talks to the jar over its standard streams: one line of JSON with the settings comes in first
// (the claim secret among them, so it is in no command line or environment), log lines
// "LEVEL<TAB>message" go out, and it stops when its standard input ends: the jar closing it, or the
// proxy's process ending in any way.
package main

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"delta/core/bridge"
	"delta/core/host"
	"delta/core/service"

	"github.com/google/uuid"
)

// version is set with -ldflags "-X main.version=...".
var version = "dev"

// settings are what the jar sends.
type settings struct {
	Listen     string `json:"listen"` // the Java port
	MOTD       string `json:"motd"`
	MaxPlayers int    `json:"max_players"`
	// Target is the proxy's listener on this machine: "nethernet:host:port", or
	// "raknet-signed:host:port" for a RakNet-only listener.
	Target  string            `json:"target"`
	Secret  string            `json:"secret"` // the claim secret, hex
	DataDir string            `json:"data_dir"`
	Debug   bool              `json:"debug"`
	Options map[string]string `json:"options"` // core options (docs/CONFIG.md)
}

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "-version" || os.Args[1] == "--version") {
		fmt.Println(version)
		return
	}
	if err := run(os.Stdin, os.Stdout); err != nil {
		fmt.Printf("%s\t%v\n", host.Error, err)
		os.Exit(1)
	}
}

func run(in io.Reader, out io.Writer) error {
	// Ctrl+C in the proxy's console reaches this process too: the proxy stops it, in its own order.
	signal.Ignore(os.Interrupt)
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)

	r := bufio.NewReader(in)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return errors.New("this program is part of the Delta plugin for WaterdogPE: the plugin starts it")
	}
	var s settings
	if err := json.Unmarshal(line, &s); err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	secret, err := hex.DecodeString(s.Secret)
	if err != nil || len(secret) < 32 {
		return errors.New("settings: no claim secret")
	}
	stdin := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, r)
		close(stdin)
	}()

	logs := host.LogQueue()
	logs.SetDebug(s.Debug)
	var mu sync.Mutex
	flush := func() {
		mu.Lock()
		defer mu.Unlock()
		if text := host.DrainLogs(); text != "" {
			_, _ = io.WriteString(out, text)
		}
	}
	go func() {
		for range time.Tick(200 * time.Millisecond) {
			flush()
		}
	}()
	defer flush()

	ns := bridge.DefaultNamespace()
	if v := s.Options["namespace_uuid"]; v != "" {
		if u, err := uuid.Parse(v); err == nil {
			ns = u
		}
	}
	cfg := service.Config{Mode: "bridge", Listen: s.Listen, Bedrock: s.Target, DataDir: s.DataDir,
		Debug: s.Debug, MOTD: s.MOTD, MaxPlayers: s.MaxPlayers, Options: s.Options}
	svc, err := service.StartBridge(cfg, logs, service.Overrides{Identity: bridge.NewWaterdogIdentity(secret, ns)})
	if err != nil {
		return err
	}
	logs.Add(host.Info, "Delta %s for WaterdogPE: Java players join on %s", version, s.Listen)
	select {
	case <-stdin:
	case <-term:
	}
	logs.Add(host.Info, "stopping")
	return svc.Stop(time.Now().Add(8 * time.Second))
}

// The process keeps the packs' screens in memory, which hardly change: without this Go lets the heap
// grow to twice their size before it cleans up.
func init() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(40)
	}
}
