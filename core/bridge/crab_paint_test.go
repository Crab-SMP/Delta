package bridge

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/ezchr/go-mcjava/latest"
)

func TestPaint(t *testing.T) {
	const fire = "{flow #C2182B #FFC24A}"
	l := readPaint("§fA " + fire + "Coins{/} {pop}§e12")
	if !l.moves || l.value != "§e12" || len(l.parts) != 4 {
		t.Fatalf("%+v", l)
	}
	words := ""
	c := l.paint(1, 0, popTicks)
	for _, e := range c.Extra {
		words += e.Text
		for _, x := range e.Extra {
			words += x.Text
		}
	}
	if words != "A Coins 12" {
		t.Errorf("%q", words)
	}
	now, later := l.paint(1, 0, popTicks), l.paint(1, 20, popTicks)
	if bytes.Equal(now.Bytes(), later.Bytes()) {
		t.Error("the colours stand still")
	}
	fade := readPaint("{fade #FF0000 #FFFFFF}§lCrab{/}")
	if a, b := fade.paint(0, 0, popTicks), fade.paint(3, 50, popTicks); fade.moves || !bytes.Equal(a.Bytes(), b.Bytes()) || a.Extra[0].Color != "#FF0000" || a.Extra[len(a.Extra)-1].Color != "#FFFFFF" {
		t.Errorf("a fade moves, or does not go from the first colour to the last: %+v", a)
	}
	if still := readPaint("§7no {tags} here {/}"); still.moves || len(still.parts) != 1 {
		t.Errorf("%+v", still)
	}
}

func TestBoardMoves(t *testing.T) {
	p, take := fixPlayer(t)
	tick := func(n int) (out []outPacket) {
		for range n {
			if !p.board9.on {
				return append(out, take()...)
			}
			p.board9.tick++
			if p.board9.tick%titleEvery == 0 {
				p.paintBoard(true, false)
			}
			out = append(out, take()...)
		}
		return
	}
	p.showBoard("§cStill", []string{"§7one", "§7Coins {pop}§e1"})
	if n := count(take(), latest.ClientboundPlaySetScore); n != 2 {
		t.Fatalf("%d lines", n)
	}
	if out := tick(40); len(out) != 0 {
		t.Errorf("a board that does not move sends %d packets", len(out))
	}
	p.showBoard("§cStill", []string{"§7one", "§7Coins {pop}§e2"})
	if n := count(take(), latest.ClientboundPlaySetScore); n != 1 {
		t.Errorf("a changed value sends %d lines", n)
	}
	if n := count(tick(40), latest.ClientboundPlaySetScore); n < 3 || n > 6 {
		t.Errorf("a changed value fades in %d steps", n)
	}
	p.showBoard("§cStill", []string{"§7one"})
	if out := take(); count(out, latest.ClientboundPlayResetScore) != 1 || len(p.board9.lines) != 1 {
		t.Error("a line that is gone stays")
	}
	p.showBoard("", nil)
	if p.board9.on || len(tick(10)) != 1 {
		t.Error("the sidebar does not go")
	}
}

// CRAB_BOARD=<the server's sidebar> measures it, CRAB_OUT=<file> writes what it looks like.
func TestBoardShow(t *testing.T) {
	raw, err := os.ReadFile(os.Getenv("CRAB_BOARD"))
	if err != nil {
		t.Skip("CRAB_BOARD not set")
	}
	var in struct {
		T string
		L []string
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	p, take := fixPlayer(t)
	p.showBoard(in.T, in.L)
	take()
	var frames [][]any
	size, packed, packets := 0, 0, 0
	const ticks = 200
	for i := range ticks {
		if i == 40 {
			for j, l := range in.L {
				in.L[j] = strings.Replace(l, "{pop}§e", "{pop}§e9", 1)
			}
			p.showBoard(in.T, in.L)
		}
		p.board9.tick++
		if p.board9.tick%titleEvery == 0 {
			p.paintBoard(true, false)
			b := &p.board9
			f := []any{b.title.paint(0, b.tick, popTicks)}
			at := b.tick - b.tick%lineEvery
			for j := range b.lines {
				f = append(f, b.lines[j].paint(j+1, at, at-b.lines[j].changed))
			}
			frames = append(frames, f)
		}
		for _, pk := range take() {
			packets++
			size += len(pk.w.B)
			if len(pk.w.B) < 256 {
				packed += len(pk.w.B)
				continue
			}
			var z bytes.Buffer
			w := zlib.NewWriter(&z)
			_, _ = w.Write(pk.w.B)
			_ = w.Close()
			packed += z.Len()
		}
	}
	t.Logf("a second: %d packets, %.1f KB, %.1f KB compressed", packets*20/ticks, float64(size)*20/ticks/1024, float64(packed)*20/ticks/1024)
	if f := os.Getenv("CRAB_OUT"); f != "" {
		raw, _ := json.Marshal(frames)
		_ = os.WriteFile(f, raw, 0o600)
	}
}

func BenchmarkBoard(b *testing.B) {
	l := readPaint("{flow #C2182B #F0392B #FF7A2F #FFC24A}discord.gg/es6snXqXW5{/}")
	for i := range b.N {
		c := l.paint(3, i, popTicks)
		c.Bytes()
	}
}

// TestTabShow writes the player list's painted lines for a picture (CRAB_TAB in, CRAB_OUT out).
func TestTabShow(t *testing.T) {
	raw, err := os.ReadFile(os.Getenv("CRAB_TAB"))
	if err != nil {
		t.Skip("CRAB_TAB not set")
	}
	var in struct {
		H, F []string
		N    []tabRow
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	p, _ := fixPlayer(t)
	p.javaPing.add(24e6)
	paint := func(ls []string, step int) (out []any) {
		for _, l := range ls {
			line := readPaint(strings.ReplaceAll(l, tabPing, p.tabPing()))
			out = append(out, line.paint(0, step, popTicks))
		}
		return out
	}
	var rows []string
	for _, r := range in.N {
		rows = append(rows, r.Text)
	}
	var frames [][][]any
	for s := 0; s < 160; s += shineTicks {
		frames = append(frames, [][]any{paint(in.H, s), paint(rows, s), paint(in.F, s)})
	}
	b, _ := json.Marshal(frames)
	if err := os.WriteFile(os.Getenv("CRAB_OUT"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}
