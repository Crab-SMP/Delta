package service

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	jserver "github.com/ezchr/go-mcjava/server"
	"github.com/ezchr/go-mcjava/wire"
)

const testList = `{"lines": [{"left": "{icon items item/diamond_sword} §bᴅᴜᴇʟꜱ", "middle": "{icon blocks block/fire_coral} {fade #FF8F86 #EE1111}§lCrabSMP{/}", "right": "§f11"}, {"middle": "b"}]}`

// TestList asks a port for the server list as clients of two versions do.
func TestList(t *testing.T) {
	dir := t.TempDir()
	if f := os.Getenv("CRAB_MOTD"); f != "" {
		b, _ := os.ReadFile(f)
		_ = os.WriteFile(filepath.Join(dir, "motd.json"), b, 0o644)
	} else {
		_ = os.WriteFile(filepath.Join(dir, "motd.json"), []byte(testList), 0o644)
	}
	_ = os.WriteFile(filepath.Join(dir, "motd.txt"), []byte("plain"), 0o644)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	list := &statusFiles{dir: dir}
	mux := newPortMux(ln, http.NotFoundHandler(), func(v int32) []byte {
		st := list.apply(jserver.Status{MaxPlayers: 100, Online: 11})
		return statusJSON(st, list.picturesNow(), v)
	}, false)
	defer mux.Close()
	ask := func(protocol, intent int32) map[string]any {
		nc, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer nc.Close()
		_ = nc.SetDeadline(time.Now().Add(5 * time.Second))
		c := wire.NewConn(nc)
		var w wire.Writer
		w.VarInt(protocol)
		w.String("play.crabsmp.net")
		w.Uint16(25565)
		w.VarInt(intent)
		_ = c.Send(0, w.B)
		if intent != 1 {
			return nil
		}
		_ = c.Send(0, nil)
		_, body, err := c.ReadPacket()
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(wire.NewReader(body).String(1<<20)), &m); err != nil {
			t.Fatal(err)
		}
		_ = c.Send(1, []byte("12345678"))
		if id, pong, err := c.ReadPacket(); err != nil || id != 1 || string(pong) != "12345678" {
			t.Errorf("no pong: %v", err)
		}
		return m
	}
	m := ask(778, 1)
	js, _ := json.Marshal(m["description"])
	for _, want := range []string{`"object":"atlas"`, `"sprite":"minecraft:item/diamond_sword"`, `"atlas":"minecraft:items"`} {
		if !strings.Contains(string(js), want) {
			t.Errorf("%s is missing in %s", want, js)
		}
	}
	if strings.Contains(string(js), `"player"`) {
		t.Error("a player head: the client writes [unknown player head]")
	}
	if out := os.Getenv("CRAB_OUT"); out != "" {
		_ = os.WriteFile(out, js, 0o644)
	}
	if m["version"].(map[string]any)["protocol"] != 778.0 || m["players"].(map[string]any)["online"] != 11.0 {
		t.Errorf("status %v", m)
	}
	if d := ask(767, 1)["description"].(map[string]any); d["text"] != "plain" || d["extra"] != nil {
		t.Errorf("an old client gets %v", d)
	}
	// A login is still the listener's.
	got := make(chan net.Conn, 1)
	go func() { c, _ := mux.Accept(); got <- c }()
	ask(778, 2)
	select {
	case c := <-got:
		if b, _ := bufio.NewReader(c).ReadByte(); b == 0 {
			t.Error("the handshake is gone")
		}
		_, _ = io.Copy(io.Discard, c)
	case <-time.After(3 * time.Second):
		t.Error("the login never came")
	}
}

func TestListGap(t *testing.T) {
	for px := 12; px < 90; px++ {
		w := 0
		for _, g := range gap(px) {
			m := g.(map[string]any)
			n := len(m["text"].(string)) * 4
			if m["bold"] == true {
				n = n * 5 / 4
			}
			w += n
		}
		if w != px {
			t.Errorf("a gap of %d is %d", px, w)
		}
	}
	if _, w := listText("§lIi{icon blocks block/fire_coral} x"); w != 5+3+8+4+6 {
		t.Errorf("width %d", w)
	}
}
