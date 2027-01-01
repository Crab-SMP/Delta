package bridge

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func TestPacketLog(t *testing.T) {
	dir := t.TempDir()
	l := newPacketLog(dir, "Steve")
	us, them := &net.UDPAddr{Port: 1}, &net.UDPAddr{Port: 2}
	l.add(packet.IDRequestNetworkSettings, []byte{1, 2}, us)
	l.add(packet.IDLogin, []byte("token"), us)
	l.add(packet.IDPlayStatus, []byte{3}, them)
	_ = l.f.Close()
	files, _ := filepath.Glob(filepath.Join(dir, "packets-Steve-*.log"))
	if len(files) != 1 {
		t.Fatalf("logs: %v", files)
	}
	b, _ := os.ReadFile(files[0])
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 3 || !strings.HasSuffix(lines[0], "> 193 2 0102") || !strings.HasSuffix(lines[1], "> 1 5 ") || !strings.HasSuffix(lines[2], "< 2 1 03") {
		t.Fatalf("log: %q", lines)
	}
}
