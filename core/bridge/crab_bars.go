package bridge

import (
	"encoding/json"
	"strings"

	"github.com/ezchr/go-mcjava/text"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Things the engine tells a Java player's client in a title that is no title:
//
//	barMark + {"i": which, "t": words, "p": 0 to 1, "c": colour}   a boss bar of its own, gone when t is empty
//	digMark + "0" or "1"                                           whether the player may break blocks here

const (
	barMark = "§j§b§b"
	digMark = "§j§k§b"
	barIDs  = int64(-1) << 61 // no actor's
	maxBars = 8
)

// barColours are Bedrock's numbers, as bossEvent reads them.
var barColours = map[string]byte{"pink": 0, "blue": 1, "red": 2, "green": 3, "yellow": 4, "purple": 5, "white": 7}

type crabBars struct{ ids map[string]int64 }

func (p *Player) crabSign(t string) bool {
	if rest, ok := strings.CutPrefix(t, digMark); ok {
		p.mayDig(rest != "0")
		return true
	}
	rest, ok := strings.CutPrefix(t, barMark)
	if !ok {
		return false
	}
	var in struct {
		I, T, C string
		P       float32
	}
	if err := json.Unmarshal([]byte(rest), &in); err != nil {
		p.log.Warn("bad bar from the server", "err", err)
		return true
	}
	id, known := p.bars.ids[in.I]
	if !known {
		if in.T == "" || len(p.bars.ids) >= maxBars {
			return true
		}
		if p.bars.ids == nil {
			p.bars.ids = map[string]int64{}
		}
		id = barIDs + int64(len(p.bars.ids))
		p.bars.ids[in.I] = id
	}
	if in.T == "" {
		p.bossEvent(&packet.BossEvent{BossEntityUniqueID: id, EventType: packet.BossEventHide})
		return true
	}
	p.bossEvent(&packet.BossEvent{BossEntityUniqueID: id, EventType: packet.BossEventShow, BossBarTitle: in.T, HealthPercentage: in.P, Colour: barColours[in.C]})
	return true
}

// mayDig is told by the server. Where it puts every block back (spawn, the arenas) the client gets a digging speed of 0:
// it then never takes a block away by itself, and nobody falls through one that is still there.
func (p *Player) mayDig(may bool) {
	if p.noDig == !may {
		return
	}
	p.noDig = !may
	p.sendDigSpeed()
	if !may {
		a := &p.win.act
		a.next, a.javaDone = nil, false
	}
}

func (p *Player) sendDigSpeed() {
	speed := 1.0
	if p.noDig {
		speed = 0
	}
	p.sendAttributes([]string{"minecraft:block_break_speed"}, []float64{speed})
}

// giveTitleTimes sends the times a title was given. They wait for it: a Java client ends a title it shows when it
// hears of times of 0, which every message of the engine in a title comes with.
func (p *Player) giveTitleTimes() {
	if t := p.titleTimes; t != nil {
		p.titleTimes = nil
		p.sendTitleTimes(t[0], t[1], t[2])
	}
}

// PaintedText is a text with colours (crab_paint.go) as it is at rest.
func PaintedText(s string) text.Component {
	l := readPaint(s)
	return l.paint(0, 0, popTicks)
}

func init() {
	OnTick((*Player).giveTitleTimes)
	OnReset(func(p *Player, newConn bool) {
		if newConn {
			p.noDig = false
			p.bars = crabBars{}
		}
	})
}
