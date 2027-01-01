package bridge

// With the login trace on (logintrace.go: the debug_login file), every packet of a connection to a
// server is also written with its bytes to a file of its own in the data folder, both ways: what a
// server that drops a player was sent and what it sent last. The login packets are listed without
// their bytes, which hold the account's tokens.

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// packetLogBytes is the most of one packet that is written.
const packetLogBytes = 4096

type packetLog struct {
	mu    sync.Mutex
	f     *os.File
	start time.Time
	local string // our address: what the first packet, one of ours, came from
}

// newPacketLog opens a log in dir, nil when it cannot.
func newPacketLog(dir, player string) *packetLog {
	if dir == "" {
		return nil
	}
	name := fmt.Sprintf("packets-%s-%s.log", filepath.Base(player), time.Now().Format("150405"))
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil
	}
	return &packetLog{f: f, start: time.Now()}
}

// add writes one packet: seconds since the dial, > for ours and < for the server's, the id, the
// size and the bytes.
func (l *packetLog) add(id uint32, payload []byte, src net.Addr) {
	from := ""
	if src != nil {
		from = src.String()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.local == "" {
		l.local = from
	}
	dir := "<"
	if from == l.local {
		dir = ">"
	}
	body := payload[:min(len(payload), packetLogBytes)]
	switch id {
	case packet.IDLogin, packet.IDServerToClientHandshake, packet.IDClientToServerHandshake, packet.IDSubClientLogin:
		body = nil
	}
	_, _ = fmt.Fprintf(l.f, "%.3f %s %d %d %x\n", time.Since(l.start).Seconds(), dir, id, len(payload), body)
}
