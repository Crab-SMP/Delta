package bridge

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGuard(t *testing.T) {
	dir := t.TempDir()
	setOption(t, "name_prefix", "_")
	was := cfg.DataDir
	cfg.DataDir = dir
	t.Cleanup(func() { cfg.DataDir = was })
	_ = os.WriteFile(filepath.Join(dir, "vpn.txt"), []byte("198.51.100.0/24\nnonsense\n0.0.0.0/0\n"), 0o644)
	g := &guard{}
	if err := g.load(dir); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	at := func(ip string) net.Addr { return &net.TCPAddr{IP: net.ParseIP(ip), Port: 5} }
	join := func(name, id, ip string) (string, guardSession) {
		_, why, s := g.admit(name, id, at(ip), now)
		return why, s
	}
	if why, s := join("Crab", "1", "203.0.113.5"); why != "" || len(s.alts) != 0 {
		t.Fatal(why, s.alts)
	}
	if why, s := join("Other", "2", "203.0.113.5"); why != "" || len(s.alts) != 1 || s.alts[0] != "Crab" {
		t.Errorf("an alt: %q %v", why, s.alts)
	}
	if why, _ := join("Vpn", "3", "198.51.100.9"); why != "VPN or proxy" {
		t.Errorf("a VPN: %q", why)
	}
	if _, err := g.do(guardOrder{Action: "excuse", Name: "_vpn"}); err != nil {
		t.Error(err)
	}
	if why, s := join("Vpn", "3", "198.51.100.9"); why != "" || !s.vpn {
		t.Errorf("an excused VPN: %q", why)
	}
	if _, err := g.do(guardOrder{Action: "ban", Name: "crab", Reason: "test", Minutes: 10}); err != nil {
		t.Error(err)
	}
	if why, _ := join("NewName", "1", "203.0.113.5"); why != "banned: test" {
		t.Errorf("a banned account with a new name: %q", why)
	}
	h := &guard{}
	if err := h.load(dir); err != nil || len(h.data.Bans) != 1 || len(h.data.Accounts) != 3 {
		t.Errorf("read back: %v %+v", err, h.data)
	}
	now = now.Add(11 * time.Minute)
	if why, _ := join("Crab", "1", "203.0.113.5"); why != "" {
		t.Errorf("after the ban: %q", why)
	}
	if _, err := g.do(guardOrder{Action: "kick", Name: "Nobody"}); err == nil {
		t.Error("kicked someone who is not there")
	}
	b, _ := os.ReadFile(filepath.Join(dir, "guard.json"))
	if string(b) == "" || contains(string(b), "203.0.113") {
		t.Error("an address is written down")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
