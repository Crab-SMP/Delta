package bridge

import (
	"encoding/json"
	"strings"

	"github.com/ezchr/go-mcjava/latest"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Titles the server makes for Java players: boardMark and {"t": title, "l": lines} is the sidebar,
// shown as Java's own; no lines takes it away.

const (
	boardMark      = "§j§s§b"
	boardObjective = "crab_board"
	boardMax       = 15
)

type crabBoard struct {
	on    bool
	age   int // ticks since it was sent whole
	title string
	lines []string
}

func (p *Player) crabTitle(pk *packet.SetTitle, t string) bool {
	if p.crabTabList(t) {
		return true
	}
	rest, ok := strings.CutPrefix(t, boardMark)
	if !ok {
		return false
	}
	var in struct {
		T string   `json:"t"`
		L []string `json:"l"`
	}
	if err := json.Unmarshal([]byte(rest), &in); err != nil {
		p.log.Warn("bad sidebar from the server", "err", err)
		return true
	}
	p.showBoard(in.T, in.L[:min(len(in.L), boardMax)])
	return true
}

func (p *Player) showBoard(title string, lines []string) {
	b := &p.board9
	if len(lines) == 0 {
		if b.on {
			w := p.pk()
			w.String(boardObjective)
			w.Byte(1)
			p.send(latest.ClientboundPlaySetObjective, w)
		}
		*b = crabBoard{}
		return
	}
	if !b.on || b.title != title {
		w := p.pk()
		w.String(boardObjective)
		if b.on {
			w.Byte(2)
		} else {
			w.Byte(0)
		}
		writeText(w, title)
		w.VarInt(0)
		w.Bool(true)
		w.VarInt(0)
		p.send(latest.ClientboundPlaySetObjective, w)
	}
	for i, l := range lines {
		if b.on && i < len(b.lines) && b.lines[i] == l {
			continue
		}
		w := p.pk()
		w.String(boardObjective + string(rune('a'+i)))
		w.String(boardObjective)
		w.VarInt(int32(boardMax - i))
		w.Bool(true)
		c := bedrockText(l)
		w.B = append(w.B, c.Bytes()...)
		w.Bool(true)
		w.VarInt(0)
		p.send(latest.ClientboundPlaySetScore, w)
	}
	for i := len(lines); i < len(b.lines); i++ {
		w := p.pk()
		w.String(boardObjective + string(rune('a'+i)))
		w.Bool(true)
		w.String(boardObjective)
		p.send(latest.ClientboundPlayResetScore, w)
	}
	first := !b.on
	b.on, b.title, b.lines = true, title, append([]string(nil), lines...)
	if first {
		p.sendDisplayObjective(1, boardObjective)
	}
}

// boardEvery is how often the sidebar is sent again whole, so nothing that took it off a client's screen
// keeps it off.
const boardEvery = 20 * 20

func (p *Player) renewBoard() {
	b := p.board9
	p.send(latest.ClientboundPlayBundleDelimiter, p.pk())
	p.showBoard("", nil)
	p.showBoard(b.title, b.lines)
	p.send(latest.ClientboundPlayBundleDelimiter, p.pk())
}

func init() {
	OnTick(func(p *Player) {
		b := &p.board9
		if !b.on || !p.javaLoaded {
			return
		}
		if b.age++; b.age == 1 || b.age >= boardEvery {
			p.renewBoard()
			p.board9.age = 2
		}
	})
	OnReset(func(p *Player, newConn bool) {
		if newConn {
			p.showBoard("", nil)
		}
		p.board9.age = 0
	})
}
