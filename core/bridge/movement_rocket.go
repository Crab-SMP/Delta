package bridge

import (
	"math"

	"github.com/ezchr/go-mcjava/latest"

	"delta/core/internal/bdsphys"
)

// A rocket used on an elytra. The server pushes from the first input after the use it is told of, the Java client
// from the tick after the one it has the rocket in. Told at once, the server's player flew a round trip ahead and
// the client was thrown on after it. So the client is given a rocket of its own at once, with a ping behind it,
// and the server is told of the use when the answer is there: both are pushed in the same inputs. It is the
// delay a Java server has too. The server's own rocket for it is shown but pushes nobody on the client.

// rocketBoost is the push of the player's own rockets.
type rocketBoost struct {
	rocket    int32  // the Java entity the client was given (0: none)
	ping      int32  // the ping behind it (0: answered)
	pings     int32  // how many were sent
	sent, lag uint64 // the input the rocket was given after, and how many it took to get there
	waiting   int    // uses the server is not told of yet
	from, end uint64 // the first and the last input pushed (from 0: none yet)
	told      bool   // the server said until when
	real      uint64 // the server's rocket, by runtime id
}

const (
	rocketWait = 40 // inputs until a client that never answers is taken to have the rocket
	// shortestPush is how many inputs a rocket pushes at least (flight 1): until the server says, that is assumed.
	shortestPush = 20
	noEntity   = math.MaxInt32 - 1
)

// left is how many inputs of the push there are from input i on.
func (b *rocketBoost) left(i uint64) int {
	if b.from == 0 || i < b.from || i > b.end {
		return 0
	}
	return int(b.end - i + 1)
}

// push puts the push into the server's player as it is before input i. false: none of this is for that input.
func (b *rocketBoost) push(i uint64, s *bdsphys.State) bool {
	n := b.left(i)
	if n > 0 {
		s.BoostTicks = n
	}
	return n > 0
}

// own reports whether a rocket the server shows at input t is one of these.
func (b *rocketBoost) own(t uint64) bool { return b.from != 0 && b.waiting == 0 && t <= b.end+rocketWait }

// useRocket takes over a rocket used while gliding: true, it is not to be told to the server now.
func (p *Player) useRocket(name string) bool {
	m := &p.mv
	if name != "minecraft:firework_rocket" || !m.gliding || !m.sim.srv.Gliding {
		return false
	}
	b := &m.boost
	if b.rocket == 0 && !p.giveRocket() {
		return false
	}
	b.waiting++
	p.launchRocket() // the client may have its rocket already
	return true
}

// giveRocket shows the client a rocket fired by itself.
func (p *Player) giveRocket() bool {
	typ := p.ver().BuiltinID("minecraft:entity_type", "minecraft:firework_rocket")
	if typ < 0 || p.ents == nil {
		return false
	}
	m := &p.mv
	b := &m.boost
	id := p.ents.next
	p.ents.next++
	p.send(latest.ClientboundPlayBundleDelimiter, p.pk())
	w := p.pk()
	w.VarInt(id)
	w.UUID(entityUUID(uint64(id) | 1<<62))
	w.VarInt(typ)
	w.Float64(m.pos[0])
	w.Float64(m.pos[1])
	w.Float64(m.pos[2])
	w.LpVec3(0, 0, 0)
	w.Angle(0)
	w.Angle(0)
	w.Angle(0)
	w.VarInt(0)
	p.send(latest.ClientboundPlayAddEntity, w)
	w = p.pk()
	w.VarInt(id)
	if p.dataHead(w, edFireworkAttached) {
		w.VarInt(SelfEntityID + 1)
	}
	w.Byte(0xff)
	p.send(latest.ClientboundPlaySetEntityData, w)
	p.send(latest.ClientboundPlayBundleDelimiter, p.pk())
	b.pings++
	b.rocket, b.ping, b.sent = id, -b.pings, m.tick // below 0: the pace's pings count up from 1
	w = p.pk()
	w.Int32(b.ping)
	p.send(latest.ClientboundPlayPing, w)
	return true
}

// rocketThere: the client has its rocket, between the input just made and the next.
func (p *Player) rocketThere() {
	m := &p.mv
	b := &m.boost
	b.ping, b.lag = 0, m.tick-b.sent
	if b.end < m.tick+1 {
		// The rocket moves the client from its second tick on: it ticks after the player.
		b.from, b.end, b.told = m.tick+2, 0, false
	}
}

// launchRocket tells the server of the uses that wait, so that it pushes from input b.from on.
func (p *Player) launchRocket() {
	m := &p.mv
	b := &m.boost
	if b.ping != 0 && m.tick > b.sent+rocketWait {
		p.rocketThere()
	}
	if b.waiting == 0 || b.ping != 0 || m.tick+1 < b.from {
		return
	}
	p.flushRocket()
}

// flushRocket tells the server now of the uses that wait, ready or not: nothing that follows may overtake them.
func (p *Player) flushRocket() {
	m := &p.mv
	b := &m.boost
	if b.waiting == 0 {
		return
	}
	if b.ping != 0 && b.end < m.tick+1 {
		b.from, b.told = m.tick+1, false
	}
	for ; b.waiting > 0; b.waiting-- {
		p.writeUse()
	}
	// How long, the server says soon (serverBoosts).
	b.end = max(b.end, m.tick+uint64(max(shortestPush, m.lagTicks()+2)))
	p.rocketPushes()
}

// rocketPushes gives both players what is left of the push after the last input.
func (p *Player) rocketPushes() {
	m := &p.mv
	left := max(int(m.boost.end)-int(m.tick), 0)
	m.sim.srv.BoostTicks = left
	if e := &m.history[m.tick%historyLen]; e.tick == m.tick {
		e.srv.BoostTicks = left
	}
	if m.tick+1 >= m.boost.from {
		m.sim.cli.BoostTicks = left
	}
}

// rocketSaid: the server says its push lasts ticks inputs after input t.
func (p *Player) rocketSaid(ticks int, t uint64) {
	m := &p.mv
	b := &m.boost
	if b.from == 0 || b.waiting != 0 || t < b.sent || t > b.end { // not about these rockets
		return
	}
	end := t + uint64(max(ticks, 0))
	if b.told { // a shorter push does not replace a longer one
		end = max(end, b.end)
	}
	b.end, b.told = end, true
	if m.tick+1 >= b.from {
		m.sim.cli.BoostTicks = max(int(end)-int(m.tick), 0)
	}
}

// keepRocket holds a push the server does not tell the length of for as long as its rocket is there.
func (p *Player) keepRocket() {
	m := &p.mv
	b := &m.boost
	if b.told || b.real == 0 || b.from == 0 || b.waiting != 0 {
		return
	}
	if _, ok := p.ents.shown[b.real]; ok {
		b.end = max(b.end, m.tick+b.lag+2)
	}
}

// spendRocket takes the client's rocket away in time for its last push to be that of input b.end.
func (p *Player) spendRocket() {
	m := &p.mv
	b := &m.boost
	// The lag was counted from the use, which the client sends ahead of that tick's input: a packet sent after an
	// input is there one tick sooner.
	if b.rocket == 0 || b.ping != 0 || b.waiting != 0 || m.tick+b.lag < b.end {
		return
	}
	p.dropRocket()
}

func (p *Player) dropRocket() {
	b := &p.mv.boost
	if b.rocket == 0 {
		return
	}
	w := p.pk()
	w.VarInt(1)
	w.VarInt(b.rocket)
	p.send(latest.ClientboundPlayRemoveEntities, w)
	b.rocket = 0
}

// resetRocket forgets the rockets (a new world or a death).
func (p *Player) resetRocket() {
	p.dropRocket()
	p.mv.boost = rocketBoost{pings: p.mv.boost.pings}
}

func init() {
	OnJava(latest.ServerboundPlayPong, func(p *Player, r *wireReader) error {
		if id := r.Int32(); r.Err == nil && id != 0 && id == p.mv.boost.ping {
			p.rocketThere()
		}
		return r.Err
	})
	OnReset(func(p *Player, newConn bool) { p.resetRocket() })
	respawnHooks = append(respawnHooks, (*Player).resetRocket)
}
