package bridge

import (
	"bytes"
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
	tick  int
	title boardLine
	lines []boardLine
}

type boardLine struct {
	paintLine
	sent    []byte // what the client has
	changed int    // the tick its value changed in
}

// The title is painted every titleEvery ticks, the lines every lineEvery.
const (
	titleEvery = 2
	lineEvery  = 4
)

func (p *Player) crabTitle(pk *packet.SetTitle, t string) bool {
	if p.crabTabList(t) || p.crabSign(t) {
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
		p.hideBoard()
		*b = crabBoard{}
		return
	}
	b.title.read(title, b.tick)
	for i := len(lines); i < len(b.lines); i++ {
		if b.on {
			w := p.pk()
			w.String(boardObjective + string(rune('a'+i)))
			w.Bool(true)
			w.String(boardObjective)
			p.send(latest.ClientboundPlayResetScore, w)
		}
	}
	b.lines = append(b.lines[:min(len(b.lines), len(lines))], make([]boardLine, max(0, len(lines)-len(b.lines)))...)
	for i, l := range lines {
		b.lines[i].read(l, b.tick)
	}
	p.paintBoard(true, true)
}

func (l *boardLine) read(raw string, tick int) {
	if l.raw == raw {
		return
	}
	was := l.paintLine
	l.paintLine = readPaint(raw)
	if was.value == "" {
		l.changed = tick - popTicks // a new line is no change
	} else if was.value != l.value {
		l.changed = tick
	}
}

// due reports whether what the client has of the line is old, and keeps what it gets now.
func (l *boardLine) due(row, tick int, all bool) bool {
	if !all && !l.moves && tick-l.changed > popTicks+lineEvery {
		return false
	}
	c := l.paint(row, tick, tick-l.changed)
	now := c.Bytes()
	if bytes.Equal(now, l.sent) {
		return false
	}
	l.sent = now
	return true
}

// paintBoard sends the parts of the sidebar that look different now. all: also those that do not move.
func (p *Player) paintBoard(title, all bool) {
	b := &p.board9
	first := !b.on
	if title && b.title.due(0, b.tick, all) {
		w := p.pk()
		w.String(boardObjective)
		if first {
			w.Byte(0)
		} else {
			w.Byte(2)
		}
		w.B = append(w.B, b.title.sent...)
		w.VarInt(0)
		w.Bool(true)
		w.VarInt(0)
		p.send(latest.ClientboundPlaySetObjective, w)
	}
	if all || b.tick%lineEvery == 0 {
		for i := range b.lines {
			l := &b.lines[i]
			if !l.due(i+1, b.tick, all) {
				continue
			}
			w := p.pk()
			w.String(boardObjective + string(rune('a'+i)))
			w.String(boardObjective)
			w.VarInt(int32(boardMax - i))
			w.Bool(true)
			w.B = append(w.B, l.sent...)
			w.Bool(true)
			w.VarInt(0)
			p.send(latest.ClientboundPlaySetScore, w)
		}
	}
	if b.on = true; first {
		p.sendDisplayObjective(1, boardObjective)
	}
}

func (p *Player) hideBoard() {
	b := &p.board9
	if b.on {
		w := p.pk()
		w.String(boardObjective)
		w.Byte(1)
		p.send(latest.ClientboundPlaySetObjective, w)
	}
	b.on, b.title.sent = false, nil
	for i := range b.lines {
		b.lines[i].sent = nil
	}
}

// boardEvery is how often the sidebar is sent again whole, so nothing that took it off a client's screen
// keeps it off.
const boardEvery = 20 * 20

func (p *Player) renewBoard() {
	p.send(latest.ClientboundPlayBundleDelimiter, p.pk())
	p.hideBoard()
	p.paintBoard(true, true)
	p.send(latest.ClientboundPlayBundleDelimiter, p.pk())
}

func init() {
	OnTick(func(p *Player) {
		b := &p.board9
		if !b.on || !p.javaLoaded {
			return
		}
		b.tick++
		if b.age++; b.age == 1 || b.age >= boardEvery {
			p.renewBoard()
			b.age = 2
		} else if b.tick%titleEvery == 0 {
			p.paintBoard(true, false)
		}
	})
	OnReset(func(p *Player, newConn bool) {
		if newConn {
			p.showBoard("", nil)
		}
		p.board9.age = 0
	})
}
