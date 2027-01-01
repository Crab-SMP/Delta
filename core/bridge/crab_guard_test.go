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
	if err := javaModules.load(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { javaModules = moduleBook{} })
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
	if why, _ := join("Other", "2", "203.0.113.5"); why != "" {
		t.Fatal(why)
	}
	if m := g.seen("2", nil, now); len(m) != 1 || m[0].Name != "Crab" || m[0].Why != "the same connection" {
		t.Errorf("an alt: %+v", m)
	}
	if why, _ := join("Third", "3", "198.51.100.9"); why != "" {
		t.Errorf("a third: %q", why)
	}
	for _, v := range []struct{ joins, name, want string }{{joinsNobody, "Third", "Java is closed"}, {joinsList, "Third", "not on the beta list"}, {joinsOpen, "Third", ""}} {
		if _, err := javaModules.change(modJoins, v.joins); err != nil {
			t.Error(err)
		}
		if why, _ := join(v.name, "3", "198.51.100.9"); why != v.want {
			t.Errorf("%s: %q", v.joins, why)
		}
	}
	if _, err := javaModules.change(modJoins, "some"); err == nil {
		t.Error("took a value that is none")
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
