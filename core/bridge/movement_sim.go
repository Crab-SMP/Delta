package bridge

import (
	"math"

	"github.com/go-gl/mathgl/mgl64"

	"delta/core/internal/bdsphys"
	"delta/core/internal/javaphys"
)

// Two games move the same player: the server's player (srv) takes the inputs the bridge sends, the Java
// client's (cli) the keys. Both are run here, tick by tick, by the rules of their own game.
//
// The inputs say where the server's player is by those rules, so the server finds itself agreeing. What the
// server does to its player by itself (a correction, a hit, a teleport) names an input: it is put in there
// and the inputs since are run again.
//
// The client hears of anything only some ticks later. So both players are run on to that tick, and what they
// are apart by then is what the client is sent: one relative teleport, place and speed. No rule of either
// game is spelled out here; where they differ, the two runs differ.
//
// Near blocks whose shape is not known, on boats and the like, asleep, dead or riding there is nothing to
// run: the server's player is taken to be where the client is (follow).

// moveSim is both players.
type moveSim struct {
	srv    bdsphys.State
	cli    javaphys.State
	known  bool // both have a place
	follow bool // srv was taken from the client in the last input
	// motion and teleport are what the server did after the last input: the next one starts with it.
	motion, teleport *bdsphys.Vec3
	riptide          uint8         // the same for a launch by a trident
	last             bdsphys.Input // of the last input, without what only starts or stops something
	borne            bool          // the client stands where no block is that the bridge knows: on a boat and the like
	arc              int           // ticks until a hit's arc is over for both
	since            uint64        // the input before a teleport, or a correction after it, to where blocks are missing (0: none)
}

const (
	apartMost = 0.005 // blocks the client may be off for good
	apartLook = 2     // ticks on that are looked at
	// A hit reaches the client later than the server's player. It flies the same arc then, so it is left
	// alone unless the two end up more than arcApart apart.
	arcTicks = 20
	arcApart = 0.15
	bendMost = 0.6 // blocks a tick its speed is changed by at most for that
	// taller is how much higher or wider a block may be for one game (chests, honey): both stand at it.
	taller    = 0.13
	edgeApart = 0.03 // and how much further out over an edge a sneaking player gets on Java
)

// javaInput is what the client's keys do in this tick.
func (p *Player) javaInput() javaphys.Input {
	m := &p.mv
	on := func(a, b byte) float64 {
		v := 0.0
		if m.keys&a != 0 {
			v++
		}
		if m.keys&b != 0 {
			v--
		}
		return v
	}
	return javaphys.Input{Move: [2]float64{on(keyLeft, keyRight), on(keyForward, keyBackward)}, Yaw: m.yaw, Pitch: m.pitch,
		Jump: m.keys&keyJump != 0 && p.jumpStrength() > 0, Shift: m.keys&keyShift != 0, Sprint: m.sprinting, Using: m.use.cli, Solids: m.solids.java}
}

// start puts both players at a place, at rest.
func (m *movement) start(pos mgl64.Vec3) {
	m.sim = moveSim{known: true, srv: bdsphys.State{Pos: vec3f(pos), Vel: bdsphys.Vec3{0, restFall, 0}, OnGround: true, Width: 0.6, Height: 1.8},
		cli: javaphys.State{Pos: javaphys.Vec3(pos), Vel: javaphys.Vec3{0, restFall, 0}, OnGround: true}}
	m.raw = pos
}

// restFall is the speed down of a player that stands.
const restFall = -0.08 * 0.98

// clientTick runs the client's player over the tick that just ended and holds it to what the client said.
// It returns how far it moved by itself.
func (p *Player) clientTick() mgl64.Vec3 {
	m := &p.mv
	c := &m.sim.cli
	from := mgl64.Vec3(c.Pos)
	c.Flying, c.Gliding = p.self.flying, m.gliding || m.glideStart
	in := p.javaInput()
	next := *c
	if w := p.moves(); w != nil {
		at := p.javaAttributes()
		c.BoostTicks = p.rocketTicks()
		next = javaphys.Step(*c, &in, &at, w)
	}
	said := m.raw
	if m.fresh && m.quiet.known {
		// It answered a teleport and then said nothing: it is where it was put, or back where it last said
		// it was (it does not repeat that).
		if back := m.quiet.said; back.Sub(mgl64.Vec3(next.Pos)).Len() < said.Sub(mgl64.Vec3(next.Pos)).Len() {
			said = back
			m.raw = back
		}
	}
	off := said.Sub(mgl64.Vec3(next.Pos))
	p.watchRun(from, mgl64.Vec3(next.Pos), said)
	m.sim.borne = m.onGround && !m.fresh && len(m.pending) == 0 && off[1] > 0.02
	if off.Len() > 2e-3 {
		// Something this run does not know moved it, or stopped it.
		if debugMove {
			p.log.Info("MV client", "tick", m.tick, "off", off, "said", said, "vel", next.Vel, "ground", next.OnGround, "pending", len(m.pending))
		}
		v := said.Sub(from)
		drag := 0.91
		if c.OnGround {
			drag = 0.546
		}
		vel := javaphys.Vec3{v[0] * drag, (v[1] - 0.08) * 0.98, v[2] * drag}
		if m.onGround {
			vel[1] = restFall
		}
		if p.self.flying {
			vel[1] = v[1] * 0.6
		}
		for i := range off {
			if math.Abs(off[i]) > 1e-3 {
				next.Vel[i] = vel[i]
			}
		}
		next.OnGround, next.HorizontalHit = m.onGround, m.hCollision
	}
	next.Pos = javaphys.Vec3(said)
	*c = next
	return said.Sub(from)
}

// away reports whether the client is still where it was before the server moved it somewhere else.
func (m *movement) away() bool {
	return m.held != nil || len(m.pending) > 0 && m.pending[len(m.pending)-1].absolute
}

// catchUp runs the inputs again that a teleport had to wait in for the blocks there, once they are known: the
// server had them all the time.
func (p *Player) catchUp() {
	m := &p.mv
	t := m.sim.since
	if t == 0 || m.tick < t+2 || p.follows() {
		return
	}
	m.sim.since = 0
	if m.history[t%historyLen].tick != t {
		return // too long ago
	}
	waited := m.history[t%historyLen].waits // a correction since told where that one was
	for i := t + 1; i <= m.tick; i++ {
		if e := &m.history[i%historyLen]; e.tick == i && e.follow {
			e.follow, waited = false, true
		}
	}
	if waited {
		p.rerun(t)
		m.sim.follow = false
	}
}

// follows reports whether the server's player can only be taken from the client in this tick.
func (p *Player) follows() bool {
	m := &p.mv
	w := p.moves()
	if w == nil || p.self.sleeping || p.self.dead || p.self.mode == GameSpectator || p.ents.ride.uniq != 0 {
		return true
	}
	w.unknown = false
	places := []mgl64.Vec3{vec3d(m.sim.srv.Pos), mgl64.Vec3(m.sim.cli.Pos)}
	if m.away() {
		places = places[:1]
	}
	for _, at := range places {
		for _, dx := range []float64{-0.4, 0.4} {
			for _, dz := range []float64{-0.4, 0.4} {
				for _, dy := range []float64{-0.1, 0.9, 1.8} {
					w.at(at.Add(mgl64.Vec3{dx, dy, dz}))
				}
			}
		}
	}
	if w.unknown {
		return true
	}
	return m.sim.borne && !m.away()
}

// serverTick runs the server's player over an input and gives the place to say in it.
func (p *Player) serverTick(in bdsphys.Input) mgl64.Vec3 {
	m := &p.mv
	s := &m.sim
	in.Motion, in.Teleport = s.motion, s.teleport
	s.motion, s.teleport = nil, nil
	in.Riptide, s.riptide = s.riptide, 0
	p.releaseTick()
	if p.useTick(); m.use.srv {
		in.UseModifier = bdsphys.UseDefault
	}
	in.NearSolid = m.solids.near
	pistons, moving := p.pistonsAt(m.tick)
	in.Pistons, in.Solids = pistons, append(m.solids.bds[:len(m.solids.bds):len(m.solids.bds)], moving...)
	if in.Riptide > 0 {
		s.arc = arcTicks // the client launches itself
	}
	p.catchUp()
	s.follow = p.follows()
	waits := s.follow && p.moves() != nil && p.moves().unknown
	if s.follow && m.away() {
		s.srv.Pos, s.srv.Vel = vec3f(m.pos), bdsphys.Vec3{} // see catchUp
	} else if s.follow {
		fly, glide, sprint, sneak := p.self.flying, m.gliding, m.sprinting, in.Sneak
		s.srv = bdsphys.State{Pos: vec3f(m.pos), Vel: vec3f(mgl64.Vec3(s.cli.Vel)), OnGround: m.onGround, Width: 0.6, Height: 1.8,
			Flying: fly, Gliding: glide, Sprinting: sprint, Sneaking: sneak, NoAccept: s.srv.NoAccept, Credit: s.srv.Credit,
			WasJump: in.Jump, GlideTicks: s.srv.GlideTicks + 1, BoostTicks: max(s.srv.BoostTicks-1, 0)}
	} else {
		// A flight asked for is flown from the input that says so.
		s.srv.Flying = p.self.flying != (m.flyChange != 0 || in.StartFly || in.StopFly)
		if m.boostSaid == 0 || m.tick > m.boostSaid+boostMemory {
			if n := p.rocketTicks(); n > 0 || m.tick > m.boostGuess {
				s.srv.BoostTicks = n // a server that does not tell of it
			}
		}
		at := p.bdsAttributes()
		s.srv = bdsphys.Step(s.srv, &in, &at, p.moves())
	}
	said := vec3d(s.srv.Pos)
	m.history[m.tick%historyLen] = sentTick{tick: m.tick, pos: said, in: in, srv: s.srv, follow: s.follow, waits: waits, moving: moving}
	s.last = in
	l := &s.last
	l.StartSprint, l.StopSprint, l.StartFly, l.StopFly, l.StartSwim, l.StopSwim = false, false, false, false, false, false
	l.Motion, l.Teleport, l.Riptide = nil, nil, 0
	return said
}

// rerun runs the inputs after t again, from what the history has for t.
func (p *Player) rerun(t uint64) {
	m := &p.mv
	e := m.history[t%historyLen]
	w := p.moves()
	if e.tick != t || w == nil {
		return
	}
	s := e.srv
	at := p.bdsAttributes()
	for i := t + 1; i <= m.tick; i++ {
		e := &m.history[i%historyLen]
		if e.tick != i {
			continue
		}
		in := e.in
		said := vec3f(e.pos)
		in.Client = &said
		if e.follow {
			s.Pos = vec3f(e.pos)
		} else {
			s = bdsphys.Step(s, &in, &at, w)
		}
		e.srv = s
	}
	m.sim.srv = s
}

// serverDid puts what the server did after input t in there. false: that input is not known any more.
func (p *Player) serverDid(t uint64, motion, teleport *bdsphys.Vec3) bool {
	m := &p.mv
	if t >= m.tick || t == 0 {
		if motion != nil {
			m.sim.motion = motion
		}
		if teleport != nil {
			m.sim.teleport, m.sim.motion = teleport, nil
		}
		return true
	}
	e := &m.history[(t+1)%historyLen]
	if e.tick != t+1 || m.history[t%historyLen].tick != t {
		return false
	}
	if motion != nil {
		e.in.Motion = motion
	}
	if teleport != nil {
		e.in.Teleport = teleport
	}
	p.rerun(t)
	return true
}

// serverSaid puts the server's player where the server says it was after input t.
func (p *Player) serverSaid(t uint64, pos, vel mgl64.Vec3, ground bool) bool {
	m := &p.mv
	e := &m.history[t%historyLen]
	if e.tick != t || t == 0 {
		return false
	}
	e.srv.Pos, e.srv.Vel, e.srv.OnGround = vec3f(pos), vec3f(vel), ground
	p.rerun(t)
	return true
}

// serverSprints: the server says whether its player sprinted after input t.
func (p *Player) serverSprints(on bool, t uint64) {
	m := &p.mv
	if e := &m.history[t%historyLen]; t != 0 && e.tick == t && !e.follow && e.srv.Sprinting != on {
		e.srv.Sprinting = on
		p.rerun(t)
	}
}

// serverBoosts: a rocket pushes the server's player for that many ticks from input t on.
func (p *Player) serverBoosts(ticks int, t uint64) {
	m := &p.mv
	m.boostSaid = max(m.tick, 1)
	if e := &m.history[t%historyLen]; t != 0 && e.tick == t && t < m.tick {
		e.srv.BoostTicks = max(e.srv.BoostTicks, ticks)
		p.rerun(t)
		return
	}
	m.sim.srv.BoostTicks = max(m.sim.srv.BoostTicks, ticks)
}

const (
	boostMemory = 100 // ticks, longer than any rocket pushes
	boostGuess  = 10  // the shortest pushes 20: long enough for the server's word to arrive
)

// both is the two players in some coming tick.
type both struct {
	srv bdsphys.State
	cli javaphys.State
	n   int // teleports the client has by then
	i   int // ticks from now
}

// runBoth moves both on by a tick with the keys as they are.
func (p *Player) runBoth(b *both, w *moveWorld, bat *bdsphys.Attributes, jat *javaphys.Attributes, ji javaphys.Input) {
	m := &p.mv
	p.arrive(b)
	before := b.cli
	at := *jat
	at.Speed = float64(p.self.speed) * m.paceAt(b.i)
	b.cli = javaphys.Step(b.cli, &ji, &at, w)
	in := m.sim.last
	in.Client = nil
	in.Pistons, in.Solids = p.pistonsAt(m.tick + 1 + uint64(b.i))
	in.Solids = append(in.Solids, m.solids.bds...)
	if b.i == 0 {
		in.Motion, in.Teleport = m.sim.motion, m.sim.teleport
	}
	jumped := ji.Jump && before.OnGround && !b.cli.OnGround && b.cli.Pos[1] > before.Pos[1]
	in.Jump = ji.Jump && (jumped || p.keyLifts(&b.srv, w))
	in.Ascend = in.Jump
	if b.srv.Flying && m.keysNone() {
		in.Move[0] = -in.Move[0] // see sendInput: flying without keys
	}
	b.srv = bdsphys.Step(b.srv, &in, bat, w)
	b.i++
}

// arrive gives the client what it has been sent and will have before this tick.
func (p *Player) arrive(b *both) {
	m := &p.mv
	for b.n < len(m.pending) {
		t := &m.pending[b.n]
		if t.tick+uint64(m.lagTicks()) > m.tick+uint64(b.i) {
			return
		}
		t.give(&b.cli)
		b.n++
	}
}

// give puts the client's player where the teleport puts it.
func (t *pendingTeleport) give(c *javaphys.State) {
	if t.absolute {
		c.Pos = javaphys.Vec3(t.offset)
	} else {
		c.Pos = javaphys.Vec3(mgl64.Vec3(c.Pos).Add(t.offset))
	}
	if t.setsVel {
		c.Vel = javaphys.Vec3(t.vel)
	} else {
		c.Vel = javaphys.Vec3(mgl64.Vec3(c.Vel).Add(t.vel))
	}
}

// keyLifts reports whether the jump key moves the server's player without a jump.
func (p *Player) keyLifts(s *bdsphys.State, w *moveWorld) bool {
	if s.Flying {
		return true
	}
	if w == nil {
		return false
	}
	b := w.at(vec3d(s.Pos))
	if b.Liquid != bdsphys.LiquidNone {
		return true
	}
	switch b.Kind {
	case bdsphys.KindLadder, bdsphys.KindVine, bdsphys.KindScaffolding, bdsphys.KindPowderSnow:
		return true
	}
	return false
}

// apart is what the client lacks to be where the server's player is. What it cannot make up for, as a block
// is higher or wider for one of them, is left out.
func apart(b *both, shift bool) mgl64.Vec3 {
	d := vec3d(b.srv.Pos).Sub(mgl64.Vec3(b.cli.Pos))
	if (b.srv.OnGround || b.cli.OnGround) && math.Abs(d[1]) < taller {
		d[1] = 0
	}
	for i, hit := range map[int]bool{0: b.srv.CollidedX, 2: b.srv.CollidedZ} {
		if hit && b.cli.HorizontalHit && math.Abs(d[i]) < taller || shift && b.srv.OnGround && b.cli.OnGround && math.Abs(d[i]) < edgeApart {
			d[i] = 0
		}
	}
	return d
}

// settle sends the client what it will lack when that arrives, if it does not come by it alone.
func (p *Player) settle() {
	m := &p.mv
	s := &m.sim
	w := p.moves()
	if !s.known || s.follow || w == nil || m.held != nil || p.self.sleeping || p.self.dead {
		return
	}
	for _, t := range m.pending {
		if t.absolute {
			return // it is on its way to the server's place
		}
	}
	if relaxed() && !p.self.flying && !m.gliding && !s.srv.Gliding && !p.climbs(w) {
		p.easeClient(w)
		return
	}
	bat, jat, ji := p.bdsAttributes(), p.javaAttributes(), p.javaInput()
	w.unknown = false
	p.keepPace(w, ji)
	b := both{srv: s.srv, cli: s.cli}
	for range m.lagTicks() {
		p.runBoth(&b, w, &bat, &jat, ji)
	}
	b.n = min(b.n, len(m.pending))
	for ; b.n < len(m.pending); b.n++ {
		m.pending[b.n].give(&b.cli)
	}
	look, most := apartLook, apartMost
	if s.arc > 0 {
		look, most = arcTicks, arcApart
	}
	then := b
	for range look {
		p.runBoth(&then, w, &bat, &jat, ji)
	}
	if w.unknown || apart(&then, ji.Shift).Len() < most {
		return
	}
	d := apart(&b, ji.Shift)
	if s.arc > 0 {
		end := apart(&then, ji.Shift)
		if p.bend(b, end, w, &bat, &jat, ji) {
			return
		}
		if end.Len() < d.Len() && !(b.srv.OnGround && b.cli.OnGround) {
			return // at a wall: less is left to make up for when both are down
		}
	}
	if d.Len() > bigCorrection {
		p.placeAt(vec3d(b.srv.Pos), vec3d(b.srv.Vel), m.yaw, m.pitch)
		return
	}
	d = d.Add(mgl64.Vec3(javaphys.Clear(javaphys.Vec3(mgl64.Vec3(b.cli.Pos).Add(d)), &b.cli, &ji, &jat, w)))
	dv := p.aim(b, d, vec3d(b.srv.Vel).Sub(mgl64.Vec3(b.cli.Vel)), w, &bat, &jat, ji)
	if d.Len() < 1e-6 && dv.Len() < 1e-4 {
		return
	}
	s.arc = 0
	if debugMove {
		p.log.Info("MV client moved", "tick", m.tick, "lag", m.lagTicks(), "by", d, "speed", dv, "server", s.srv.Pos, "client", s.cli.Pos)
	}
	p.nudge(d, dv, false)
}

// bend gives the client of a hit the speed sideways that lets its arc end where the server's player is then (off
// is what it would lack). The two lose different speed when only one of them is on the ground as the hit comes.
// It is not put where the server's player is now: most of that is only the time the hit needed.
func (p *Player) bend(b both, off mgl64.Vec3, w *moveWorld, bat *bdsphys.Attributes, jat *javaphys.Attributes, ji javaphys.Input) bool {
	lands := func(dv mgl64.Vec3) mgl64.Vec3 {
		o := b
		o.cli.Vel = javaphys.Vec3(mgl64.Vec3(o.cli.Vel).Add(dv))
		for range arcTicks {
			p.runBoth(&o, w, bat, jat, ji)
		}
		return apart(&o, ji.Shift)
	}
	var dv mgl64.Vec3
	for _, i := range [2]int{0, 2} {
		if math.Abs(off[i]) < arcApart/3 {
			continue
		}
		// The faster, the farther, but not in proportion: a wall takes speed away.
		lo, hi := 0.0, math.Copysign(bendMost, off[i])
		for range 8 {
			dv[i] = (lo + hi) / 2
			if e := lands(dv)[i]; e*off[i] > 0 {
				lo = dv[i]
			} else {
				hi = dv[i]
			}
		}
	}
	off = lands(dv)
	if off.Len() >= arcApart {
		return false
	}
	if debugMove {
		p.log.Info("MV client bent", "tick", p.mv.tick, "speed", dv, "left", off)
	}
	p.nudge(mgl64.Vec3{}, dv, false)
	return true
}

// aim is the speed to give the client with a step so that its first tick after it ends where the server's
// player is: it brakes and turns by what it was on before.
func (p *Player) aim(b both, d, dv mgl64.Vec3, w *moveWorld, bat *bdsphys.Attributes, jat *javaphys.Attributes, ji javaphys.Input) mgl64.Vec3 {
	b.cli.Pos = javaphys.Vec3(mgl64.Vec3(b.cli.Pos).Add(d))
	b.cli.Vel = javaphys.Vec3(mgl64.Vec3(b.cli.Vel).Add(dv))
	jumps := ji.Jump && b.cli.OnGround
	p.runBoth(&b, w, bat, jat, ji)
	e := apart(&b, ji.Shift)
	for i := range e {
		if math.Abs(e[i]) < 0.3 && !(i == 1 && (jumps || b.srv.OnGround || b.cli.OnGround)) && !(i != 1 && b.cli.HorizontalHit) {
			dv[i] += e[i]
		}
	}
	return dv
}

// nudge moves the client by off and makes it vel faster, or sets its speed to vel.
func (p *Player) nudge(off, vel mgl64.Vec3, sets bool) {
	m := &p.mv
	rel := int32(relX | relY | relZ | relYaw | relPitch)
	if !sets {
		rel |= relDX | relDY | relDZ
	}
	id := p.sendPositionVel(off, vel, 0, 0, rel)
	m.pending = append(m.pending, pendingTeleport{id: id, offset: off, vel: vel, setsVel: sets, tick: m.tick})
	m.pos = m.pos.Add(off)
	p.self.pos = m.pos
}

// placed is where the server's player will be when the client can be there: until then no keys are told.
func (p *Player) placed() (pos, vel mgl64.Vec3) {
	m := &p.mv
	w := p.moves()
	s := m.sim.srv
	if w == nil {
		return vec3d(s.Pos), mgl64.Vec3{}
	}
	at := p.bdsAttributes()
	in := bdsphys.Input{Yaw: m.yaw, Pitch: m.pitch, StopSneak: true, Motion: m.sim.motion, Teleport: m.sim.teleport}
	drops := in.Teleport != nil
	w.unknown = false
	w.at(vec3d(s.Pos))
	if in.Teleport != nil {
		w.at(vec3d(*in.Teleport))
	}
	if w.unknown { // no chunk there yet
		if in.Teleport != nil {
			return vec3d(*in.Teleport), mgl64.Vec3{0, restFall, 0}
		}
		return vec3d(s.Pos), vec3d(s.Vel)
	}
	for range m.lagTicks() {
		s = bdsphys.Step(s, &in, &at, w)
		in.Motion, in.Teleport, drops = nil, nil, false
	}
	pos, vel = vec3d(s.Pos), vec3d(s.Vel)
	if drops {
		pos, vel = vec3d(*in.Teleport), mgl64.Vec3{}
	}
	if s.OnGround || drops && m.onGround {
		vel[1] = restFall
	}
	// The client's first tick there is to end where the server's player is after it.
	jat, ji := p.javaAttributes(), p.javaInput()
	c := javaphys.State{Pos: javaphys.Vec3(pos), Vel: javaphys.Vec3(vel), OnGround: m.sim.cli.OnGround, Flying: p.self.flying}
	pos = pos.Add(mgl64.Vec3(javaphys.Clear(c.Pos, &c, &ji, &jat, w))) // a hair inside the floor it would sink through
	c.Pos = javaphys.Vec3(pos)
	b := both{srv: s, cli: c, n: len(m.pending)}
	last := m.sim.last
	if !drops {
		m.sim.last = p.keysInput()
		saved, savedT := m.sim.motion, m.sim.teleport
		m.sim.motion, m.sim.teleport = nil, nil
		vel = vel.Add(p.aim(b, mgl64.Vec3{}, mgl64.Vec3{}, w, &at, &jat, ji))
		m.sim.motion, m.sim.teleport = saved, savedT
	} else {
		b.cli = javaphys.Step(b.cli, &ji, &jat, w)
		for _, i := range []int{0, 2} {
			vel[i] += pos[i] - b.cli.Pos[i]
		}
	}
	m.sim.last = last
	return pos, vel
}

// keysInput is the input the held keys make.
func (p *Player) keysInput() bdsphys.Input {
	m := &p.mv
	ji := p.javaInput()
	n := max(1, math.Hypot(ji.Move[0], ji.Move[1]))
	in := m.sim.last
	in.Move = [2]float32{float32(ji.Move[0] / n), float32(ji.Move[1] / n)}
	in.Yaw, in.Pitch, in.Jump, in.Motion, in.Teleport = m.yaw, m.pitch, false, nil, nil
	return in
}

func (m *movement) keysNone() bool {
	return m.keys&(keyForward|keyBackward|keyLeft|keyRight) == 0
}

// lagTicks is how many more ticks the client makes before it has what it is sent now.
func (m *movement) lagTicks() int { return int(math.Round(max(1, min(m.tpLag, 20)))) - 1 }

// rocketTicks is more than 0 while a rocket pushes the gliding player: as long as it is there.
func (p *Player) rocketTicks() int {
	if _, ok := p.ents.shown[p.mv.rocket]; ok && p.mv.rocket != 0 {
		return 2
	}
	return 0
}
