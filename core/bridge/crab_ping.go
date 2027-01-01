package bridge

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ezchr/go-mcjava/latest"
)

// /ping for Java players: the way from the client to this server and back, measured with Java's own keep-alives. The
// way from here to BDS is inside of the machine and no part of it. The player list has the same numbers, other Java
// players' too. Bedrock players come through a proxy, so what BDS measures is not theirs: that is not shown.

const (
	javaPingSamples = 5
	// The engine's marks in front of an answer (core/util/font.ts).
	pingTick, pingCross = "\uEFBC ", "\uEFBD "
)

type javaPing struct {
	samples []time.Duration
	shown   map[int64]int64 // unique id -> the ms this client was told for that player
}

// sharedPing is a Java player's ping for the others on the bridge, by the unique id BDS has for them.
type sharedPing struct {
	ms int64
	at time.Time
}

var javaPings sync.Map // int64 -> sharedPing

func (s *javaPing) add(d time.Duration) {
	if s.samples = append(s.samples, d); len(s.samples) > javaPingSamples {
		s.samples = s.samples[1:]
	}
}

func (s *javaPing) ms() (int64, bool) {
	if len(s.samples) == 0 {
		return 0, false
	}
	v := slices.Sorted(slices.Values(s.samples))
	return max(1, v[len(v)/2].Milliseconds()), true
}

// sharePing tells the other Java players this one's ping and this one theirs. p.mu is held.
func (p *Player) sharePing() {
	ms, ok := p.javaPing.ms()
	if !ok || p.rem == nil {
		return
	}
	now := time.Now()
	javaPings.Store(p.rem.gd.EntityUniqueID, sharedPing{ms, now})
	for _, te := range p.ents.tab {
		if !te.sent || te.uniq == 0 {
			continue
		}
		v, ok := javaPings.Load(te.uniq)
		if !ok {
			continue
		}
		sp := v.(sharedPing)
		if now.Sub(sp.at) > 30*time.Second {
			javaPings.Delete(te.uniq)
			continue
		}
		if was, told := p.javaPing.shown[te.uniq]; told && sp.ms-was > -5 && sp.ms-was < 5 {
			continue
		}
		if p.javaPing.shown == nil {
			p.javaPing.shown = map[int64]int64{}
		}
		p.javaPing.shown[te.uniq] = sp.ms
		p.sendLatency(te.id, sp.ms)
	}
}

func (p *Player) sendLatency(id [16]byte, ms int64) {
	w := p.pk()
	w.Byte(tabLatency)
	w.VarInt(1)
	w.UUID(id)
	w.VarInt(int32(ms))
	p.send(latest.ClientboundPlayPlayerInfoUpdate, w)
}

func pingWords(who string, ms int64, ok bool) string {
	if !ok {
		return pingTick + "§7" + who + " ping is still being measured. Try again in a few seconds."
	}
	return fmt.Sprintf(pingTick+"§7%s ping: %s%d ms", who, pingColour(ms), ms)
}

func pingColour(ms int64) string {
	switch {
	case ms >= 200:
		return "§c"
	case ms >= 100:
		return "§e"
	}
	return "§a"
}

// crabPing is /ping [player]. Called without p.mu.
func (p *Player) crabPing(args []string) {
	name := strings.Trim(strings.TrimSpace(strings.Join(args, " ")), `"`)
	if name == "" || strings.EqualFold(name, p.name) {
		p.mu.Lock()
		ms, ok := p.javaPing.ms()
		p.mu.Unlock()
		p.Message(pingWords("Your", ms, ok))
		return
	}
	if v, ok := players.Load(strings.ToLower(name)); ok {
		o := v.(*Player)
		o.mu.Lock()
		ms, known := o.javaPing.ms()
		o.mu.Unlock()
		p.Message(pingWords(o.name+"'s", ms, known))
		return
	}
	p.Message(pingCross + "§c" + name + " is not playing on Java right now.")
}

// javaNames are the Java players on the bridge, for the command's suggestions.
func javaNames(*Player) []string {
	var out []string
	players.Range(func(_, v any) bool {
		out = append(out, v.(*Player).name)
		return true
	})
	slices.Sort(out)
	return out
}

func init() {
	LocalCommand("ping", (*Player).crabPing)
	OnReset(func(p *Player, newConn bool) {
		if newConn {
			p.javaPing.shown = nil
		}
	})
}
