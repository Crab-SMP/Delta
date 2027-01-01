package bridge

import (
	"github.com/sandertv/gophertunnel/minecraft/protocol"

	"delta/core/internal/bdsphys"
)

// An item in use slows both players, each by its own game's factor, and a trident with Riptide launches
// both. The Java client starts and ends it itself; the server does with the use and the release it is sent,
// so from the next input on. Whether an item really is used only the server's flag says, some ticks later:
// it is put in where the use was sent.

// itemUse is the use of an item as the two players have it.
type itemUse struct {
	srv, cli bool
	sent     uint64 // the input before the last use sent
	asked    bool   // no word of the server's to it yet
	launched uint64 // the input before the release of a trident with Riptide on it
	riptide  uint8  // its level
	name     string // the item last used
	refused  string // the item the server last did not let be used
	off      bool   // it is the off hand's (crab_offhand.go)
	start    bool   // the next input says that an off hand's use starts
	let      uint64 // the input before the client let go, until the server's flag ends too
	again    int    // times the release was sent once more
}

const (
	useWait      = 10 // ticks more than the way there and back until a use without an answer was none
	riptideTicks = 10 // a trident is held at least this long
	enchRiptide  = 30
	flagSpin     = protocol.EntityDataFlagDamageNearbyMobs
)

// slowUses are items used by holding the key that nearly always can be: that is not waited for.
var slowUses = map[string]bool{"minecraft:potion": true, "minecraft:milk_bucket": true, "minecraft:honey_bottle": true,
	"minecraft:golden_apple": true, "minecraft:enchanted_golden_apple": true, "minecraft:chorus_fruit": true,
	"minecraft:suspicious_stew": true, "minecraft:bow": true, "minecraft:trident": true, "astral:magma_bow": true, "astral:ocean_trident": true, "minecraft:spyglass": true}

// useSent: the client used an item in the air, and the server is told.
func (p *Player) useSent(name string) {
	m := &p.mv
	if m.use.srv {
		return // the client keeps asking while the key is held
	}
	m.use.sent, m.use.name, m.use.let, m.use.again = m.tick, name, 0, 0
	if name == "minecraft:firework_rocket" && m.sim.srv.Gliding {
		// It pushes from the next input on. How long, the server says soon (serverBoosts).
		m.sim.srv.BoostTicks = max(m.sim.srv.BoostTicks, boostGuess)
		m.boostGuess = m.tick + boostGuess
	}
	if (hungerFoods[name] || slowUses[name]) && name != m.use.refused {
		m.use.srv, m.use.cli, m.use.asked = true, true, true
	}
}

// useReleased: the client let go of an item with this level of Riptide on it, and the server is told.
func (p *Player) useReleased(riptide int) {
	m := &p.mv
	if riptide > 0 && m.use.cli && m.tick-m.use.sent >= riptideTicks {
		m.use.launched, m.use.riptide = m.tick, uint8(riptide)
		if m.sim.srv.InWater || p.clock.rain > 0 && p.skyAbove() {
			m.sim.riptide = m.use.riptide
			m.use.riptide = 0
		}
	}
	m.use.srv, m.use.cli, m.use.asked, m.use.sent = false, false, false, 0
	m.use.let, m.use.again = max(m.tick, 1), 0
}

// skyAbove reports whether nothing solid is over the player, so that rain gets to it.
func (p *Player) skyAbove() bool {
	w := p.moves()
	if w == nil {
		return false
	}
	at := p.mv.sim.srv.Pos
	x, y, z := int(mfloor(float64(at[0]))), int(mfloor(float64(at[1]))), int(mfloor(float64(at[2])))
	for ; y < w.w.r[1]; y++ {
		if !w.JavaBlock(x, y, z).Air {
			return false
		}
	}
	return true
}

// serverUses: the server says after input t (0: not known) whether its player uses an item.
func (p *Player) serverUses(on bool, t uint64) {
	m := &p.mv
	u := &m.use
	if on {
		if !u.srv && u.sent != 0 && m.tick-u.sent < historyLen {
			u.srv, u.cli = true, true
			p.useFrom(u.sent, bdsphys.UseDefault)
		}
		u.asked, u.refused = false, ""
		return
	}
	if u.srv && !u.asked {
		u.srv = false
		if used, _ := p.inUse(); !useOnRelease[p.itemName(used.Stack.NetworkID)] {
			u.cli = false
		}
		if t != 0 {
			p.useFrom(t, 0)
		}
	}
}

// useTick gives up on a use the server never confirmed.
func (p *Player) useTick() {
	m := &p.mv
	if u := &m.use; u.asked && m.tick-u.sent > uint64(m.lagTicks()+useWait) {
		u.asked, u.srv, u.cli, u.refused = false, false, false, u.name
		p.useFrom(u.sent, 0)
	}
}

// useFrom sets the modifier of the inputs after t.
func (p *Player) useFrom(t uint64, k float32) {
	m := &p.mv
	for i := t + 1; i <= m.tick; i++ {
		if e := &m.history[i%historyLen]; e.tick == i {
			e.in.UseModifier = k
		}
	}
	m.sim.last.UseModifier = k
	p.rerun(t)
}

// serverSpins: the server launched its player with a trident the bridge thought too dry for that.
func (p *Player) serverSpins() {
	m := &p.mv
	t := m.use.launched
	if m.use.riptide == 0 || m.tick-t >= historyLen {
		return
	}
	if e := &m.history[(t+1)%historyLen]; e.tick == t+1 {
		e.in.Riptide = m.use.riptide
		p.rerun(t)
	} else if t == m.tick {
		m.sim.riptide = m.use.riptide
	}
	m.use.riptide = 0
}
