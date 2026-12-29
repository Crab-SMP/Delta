package bridge

import (
	"math"

	"github.com/go-gl/mathgl/mgl64"
)

// What the server does to the player reaches the Java client some ticks late: a ping's worth of
// inputs is under way already, made without it. BDS has moved on meanwhile, and what it did is
// not undone by later inputs, so the bridge has to say in every input where the server's player is
// by then, and give the client what it missed.
//
// Two cases:
//   - A correction (or a stop, startDrift): the server's player has another speed than the client's.
//     Until the client is told, the two move apart by that speed each tick, slowed by the same
//     friction, so the distance is known (drift). The client gets it all in one step.
//   - A hit or a launch (SetActorMotion): the client flies the same arc as the server's player, only
//     some ticks later, and lands at the same place if nothing is in the way. So it is not moved:
//     the inputs tell the server where its own player is (ahead) until both are through the arc. BDS
//     allows 0.7 blocks of difference for 21 ticks after such a motion, so a simple model of the arc
//     is enough. Did the hit meet the two at different points of a jump, the arcs end apart (2 blocks):
//     that is reckoned as soon as the client has the hit, and it is put on the server's arc (airState).

// dragOf is what a tick leaves of a player's speed, on the ground or in the air.
func (p *Player) dragOf(ground bool) mgl64.Vec3 {
	if p.self.flying {
		return mgl64.Vec3{airDrag, flyDrag, airDrag}
	}
	if ground {
		return mgl64.Vec3{groundDrag, 0.98, groundDrag}
	}
	return mgl64.Vec3{airDrag, 0.98, airDrag}
}

// driftStep moves pos on by v where there is room; the parts of v that end at a block are gone.
func (p *Player) driftStep(pos, v mgl64.Vec3) (step, left mgl64.Vec3) {
	if v.Len() < 1e-6 {
		return step, left
	}
	if p.boxesNear(pos, v) {
		step = sweep(p.mv.col.near[1], pos, v, [3]int{1, 0, 2})
		left, _, _ = stopped(step, v)
		return step, left
	}
	for i := range v {
		if math.Abs(v[i]) < 1e-6 {
			continue
		}
		to := pos
		to[i] += v[i]
		if p.fits(to) {
			pos, step[i], left[i] = to, v[i], v[i]
		}
	}
	return step, left
}

func mul(a, b mgl64.Vec3) mgl64.Vec3 { return mgl64.Vec3{a[0] * b[0], a[1] * b[1], a[2] * b[2]} }

// startDrift tells the client that the server's player was off away from it after input t, and dv
// faster. extra goes to the client only (what the server was told beyond the client's position).
func (p *Player) startDrift(t uint64, off, dv, extra mgl64.Vec3) {
	m := &p.mv
	m.shiftHistory(t, off)
	m.lastPos = m.lastPos.Add(off)
	var ran mgl64.Vec3
	ground := m.onGround
	if e := m.history[t%historyLen]; e.tick == t {
		ground = e.ground
	}
	for i := t + 1; i <= m.tick; i++ {
		e := &m.history[i%historyLen]
		if e.tick != i {
			continue
		}
		var step mgl64.Vec3
		step, dv = p.driftStep(e.pos.Add(ran), dv)
		ran = ran.Add(step)
		dv = mul(dv, p.dragOf(ground))
		e.pos = e.pos.Add(ran)
		e.vel = e.vel.Add(dv)
		ground = e.ground
	}
	m.lastPos = m.lastPos.Add(ran)
	p.pushClient(off.Add(ran), dv, extra)
}

// pushClient moves the client on by off and makes it dv faster, as of now: it gets both some ticks later,
// with what the speed made of it by then.
func (p *Player) pushClient(off, dv, extra mgl64.Vec3) {
	m := &p.mv
	// The ticks until the client has it.
	given, v, at := off, dv, m.lastPos
	for i := 0; i < m.lagTicks(); i++ {
		var step mgl64.Vec3
		step, v = p.driftStep(at, v)
		given, at = given.Add(step), at.Add(step)
		v = mul(v, p.dragOf(m.onGround))
	}
	given, off = given.Add(extra), off.Add(extra)
	given = p.clientRoom(given)
	id := p.sendPositionVel(given, v, 0, 0, relX|relY|relZ|relYaw|relPitch|relDX|relDY|relDZ)
	m.pending = append(m.pending, pendingTeleport{id: id, offset: off, given: given, pushed: true, drift: dv, tick: m.tick})
	m.pos = m.pos.Add(off)
	p.self.pos = m.pos
}

// clientRoom is a step the client gets some ticks from now, without the part that would leave it a hair
// inside a block: it lands or reaches a wall meanwhile, and would sink or walk on through it. Only the
// place where the step ends counts (a teleport passes through blocks): past a corner it is given whole.
func (p *Player) clientRoom(d mgl64.Vec3) mgl64.Vec3 {
	m := &p.mv
	if p.world == nil || p.self.flying {
		return d
	}
	a := ahead{pos: m.pos, vel: m.history[m.tick%historyLen].vel, ground: m.onGround}
	in := moveInput{accel: m.inputAccel(), yaw: m.yaw, sprint: m.sprinting}
	for i := 0; i <= m.lagTicks()+3; i++ {
		if p.boxesNear(a.pos, d) {
			d = stepOut(m.col.near[1], a.pos, d)
		}
		p.stepAhead(&a, in)
	}
	return d
}

// inBlock is how deep a step ending inside a block sideways may be to be shortened (blocks).
const inBlock = 0.1

// stepOut shortens a step that ends inside a block: to the floor or ceiling, or back from a wall it is
// just inside of. A step that ends deeper is not about this block.
func stepOut(boxes []aabb, pos, d mgl64.Vec3) mgl64.Vec3 {
	for _, i := range []int{1, 0, 2} {
		limit := math.Abs(d[i])
		if i != 1 {
			limit = min(limit, inBlock)
		}
		depth := 0.0
		lo := pos.Add(d).Sub(mgl64.Vec3{bodyHalf, 0, bodyHalf})
		hi := pos.Add(d).Add(mgl64.Vec3{bodyHalf, bodyHeight, bodyHalf})
		for _, o := range boxes {
			if o.max[0] <= lo[0]+slack(lo[0]) || o.min[0] >= hi[0]-slack(hi[0]) || o.max[1] <= lo[1]+slack(lo[1]) ||
				o.min[1] >= hi[1]-slack(hi[1]) || o.max[2] <= lo[2]+slack(lo[2]) || o.min[2] >= hi[2]-slack(hi[2]) {
				continue
			}
			if d[i] < 0 {
				depth = max(depth, o.max[i]-lo[i])
			} else {
				depth = max(depth, hi[i]-o.min[i])
			}
		}
		if depth > 0 && depth <= limit+collideEps {
			d[i] -= math.Copysign(min(depth, math.Abs(d[i])), d[i])
		}
	}
	return d
}

// lagTicks is how many more inputs come before the client has what it is sent now.
func (m *movement) lagTicks() int { return int(math.Round(max(1, min(m.tpLag, 20)))) - 1 }

// airState is the server's player in the air while the client is on the ground, or the other way round:
// one of them jumped or landed, the other did not. They have another friction then, and the client may
// jump or land by itself before it hears of it, so a difference would come on top of that (a jump of 3
// blocks, corrected again). The client gets the server's own place and speed instead, as they will be by
// then, and until it is there the inputs say where the server's player is.
//
// The Java client keeps "on the ground" through a teleport (ClientPacketListener.handleMovePlayer sets
// place and speed only): in its first tick after it brakes as on the ground, and jumps if the key is
// down. So its place and speed are compared after that tick, and given once more if they are off.
type airState struct {
	on    bool
	srv   ahead // the server's player
	id    int32 // the teleport on its way to the client
	there bool  // the client has it
	tries int
}

const (
	airTries  = 4
	airPosOff = 0.05 // blocks; what BDS never corrects by itself
	airVelOff = 0.02
)

// startAir follows the server's player from its state after input t.
func (p *Player) startAir(t uint64, pos, vel mgl64.Vec3, ground bool) {
	m := &p.mv
	a := ahead{pos: pos, vel: vel, ground: ground}
	for i := t; i <= m.tick; i++ {
		e := &m.history[i%historyLen]
		if e.tick != i {
			continue
		}
		if i > t {
			p.stepAhead(&a, e.in)
		}
		e.pos, e.vel, e.ground = a.pos, a.vel, a.ground
	}
	m.air = airState{on: true, srv: a}
	m.lastSaid = a.pos
	p.giveAir(moveInput{accel: m.inputAccel(), yaw: m.yaw, sprint: m.sprinting})
}

// giveAir sends the client to where the server's player will be when it gets it.
func (p *Player) giveAir(in moveInput) {
	m := &p.mv
	a := m.air.srv
	in.jump = false
	for i := 0; i < m.lagTicks(); i++ {
		p.stepAhead(&a, in)
	}
	m.air.id = p.sendPositionVel(a.pos, a.vel, 0, 0, relYaw|relPitch)
	m.air.there = false
	m.air.tries++
	for i := range m.pending {
		m.pending[i].drift = mgl64.Vec3{}
	}
	m.pending = append(m.pending, pendingTeleport{id: m.air.id, tick: m.tick})
}

// airApplied: the client is at the place it was given, before its next tick. It says where that is next
// (airPlace).
func (p *Player) airApplied() {
	m := &p.mv
	m.air.there = true
	m.lift, m.edge = mgl64.Vec3{}, mgl64.Vec3{}
}

// airPlace takes the client's answer to a teleport: its next tick goes on from there.
func (m *movement) airPlace() {
	if m.air.on && m.air.there {
		m.lastPos = m.pos
	}
}

// runAir gives the server's place for this input; pos and vel are the client's after it.
func (p *Player) runAir(pos, vel mgl64.Vec3, in moveInput) mgl64.Vec3 {
	m := &p.mv
	if !m.air.on {
		return pos
	}
	if m.teleported || m.held != nil || p.self.flying || p.self.dead || p.self.sleeping || m.gliding || p.javaWet(pos) || p.sinksIn(m.air.srv.pos) {
		m.air = airState{}
		return pos
	}
	a := &m.air.srv
	p.stepAhead(a, in)
	said := a.pos
	if !m.air.there || m.fresh {
		return said
	}
	d, dv := a.pos.Sub(pos), a.vel.Sub(vel)
	if debugMove {
		p.log.Info("MV on the server's arc", "tick", m.tick, "try", m.air.tries, "off", d, "speed", dv, "ground", a.ground, "client", m.onGround)
	}
	switch {
	case a.ground == m.onGround && d.Len() < airPosOff && dv.Len() < airVelOff:
		m.lift, m.liftNew = m.lift.Add(d), true
		m.air = airState{}
	case m.air.tries >= airTries && d.Len() < 0.7: // BDS corrects more than that at once
		m.air = airState{}
	case a.ground == m.onGround:
		// It came a tick sooner or later than reckoned. Both move alike now, so the difference stays
		// what it is whenever it arrives.
		m.air.tries++
		m.air.there = false
		p.pushClient(d, dv, mgl64.Vec3{})
		m.air.id = m.pending[len(m.pending)-1].id
	default:
		p.giveAir(in)
	}
	return said
}

// loseBoost takes the sprint boost of a jump from the client that the server's player, in the air, did not
// make.
func (p *Player) loseBoost(yaw float32) {
	b := jumpBoostVec(yaw).Mul(-1)
	p.pushClient(b, b.Mul(groundDrag), mgl64.Vec3{})
}

// runDrift is one input's drift of what the client was told but has not done yet.
func (p *Player) runDrift() {
	m := &p.mv
	for i := range m.pending {
		t := &m.pending[i]
		if t.absolute {
			return
		}
		if t.drift == (mgl64.Vec3{}) {
			continue
		}
		var step mgl64.Vec3
		step, t.drift = p.driftStep(m.pos, t.drift)
		t.drift = mul(t.drift, p.dragOf(m.wasOnGround))
		t.offset = t.offset.Add(step)
		m.pos = m.pos.Add(step)
	}
}

// ahead is the server's player on an arc the client flies some ticks later.
type ahead struct {
	on     bool
	pos    mgl64.Vec3
	vel    mgl64.Vec3
	ground bool
	since  uint64 // the input the motion came after
	id     int32  // the teleport that gives the client the motion
	gone   bool   // the client has it
	// placed: the client is being put at an absolute place. Until it is there no keys are told, so the
	// server's player waits for it (or falls ahead of it).
	placed bool
	judged bool   // endsApart was asked
	skip   uint64 // the input BDS drops after its teleport (runOn)
}

// flyDrag slows a flying player's speed up and down.
const flyDrag = 0.6

// aheadTicks is how long BDS does not mind a small difference after a motion of its own.
const aheadTicks = 20

// arcsApart is how far apart two arcs may end (blocks); less is evened out at the end.
const arcsApart = 0.15

// startAhead takes in a motion the server gave the player after input t. false: not on an arc the
// bridge can follow.
func (p *Player) startAhead(vel mgl64.Vec3, t uint64) bool {
	m := &p.mv
	e := m.history[t%historyLen]
	if t == 0 || t > m.tick || e.tick != t || m.tick-t > aheadTicks || p.self.flying || p.self.dead || p.self.sleeping || m.gliding ||
		m.held != nil || m.climb.active || m.water.active || p.world == nil || p.javaWet(e.pos) || p.sinksIn(e.pos) {
		return false
	}
	for _, q := range m.pending {
		if q.absolute {
			return false
		}
	}
	m.ahead, m.air = ahead{on: true, since: t}, airState{}
	p.replayAhead(t, e.pos, vel, e.ground)
	m.ahead.id = p.sendPositionVel(mgl64.Vec3{}, vel, 0, 0, relX|relY|relZ|relYaw|relPitch)
	for i := range m.pending {
		m.pending[i].drift = mgl64.Vec3{}
	}
	m.pending = append(m.pending, pendingTeleport{id: m.ahead.id, tick: m.tick})
	return true
}

// replayAhead puts the server's player at a state after input t and runs the inputs since.
func (p *Player) replayAhead(t uint64, pos, vel mgl64.Vec3, ground bool) {
	m := &p.mv
	a := &m.ahead
	a.pos, a.vel, a.ground = pos, vel, ground
	if e := &m.history[t%historyLen]; e.tick == t {
		e.pos, e.vel, e.ground = pos, vel, ground
	}
	for i := t + 1; i <= m.tick; i++ {
		if e := &m.history[i%historyLen]; e.tick == i {
			p.stepAhead(a, e.in)
			e.pos, e.vel, e.ground = a.pos, a.vel, a.ground
		}
	}
}

// standsAt reports whether the server's player has a floor under it there.
func (p *Player) standsAt(pos mgl64.Vec3) bool {
	if down := (mgl64.Vec3{0, -0.01, 0}); p.boxesNear(pos, down) {
		return clip(p.mv.col.near[0], pos, 1, down[1]) > -0.009
	}
	return p.floorUnder(pos, pos[1]-0.01)
}

// floorUnder is solidUnder for a player with its feet at pos, above y: it stands on top of scaffolding too,
// unless it sneaks or is inside of some (not measured).
func (p *Player) floorUnder(pos mgl64.Vec3, y float64) bool {
	if p.solidUnder(pos, y) {
		return true
	}
	if p.world == nil || p.rem == nil || p.mv.keys&keyShift != 0 || p.blockName(m1(pos, 0.01)) == "scaffolding" {
		return false
	}
	for _, dx := range []float64{-playerHalf, playerHalf} {
		for _, dz := range []float64{-playerHalf, playerHalf} {
			if p.blockName(mgl64.Vec3{pos[0] + dx, y, pos[2] + dz}) == "scaffolding" {
				return true
			}
		}
	}
	return false
}

// runOn is where the server's player is by now after a teleport to pos that BDS made after input t: it
// drops the next input and runs the other ones under way from a standstill there.
func (p *Player) runOn(pos mgl64.Vec3, t uint64) ahead {
	m := &p.mv
	a := ahead{pos: pos, ground: p.world != nil && p.standsAt(pos)}
	if a.ground {
		// At rest. With no speed down the Java client does not touch the floor in its first tick, and
		// starts as slowly as in the air in the next.
		a.vel[1] = -0.08 * 0.98
	}
	e := m.history[t%historyLen]
	if t == 0 || t > m.tick || m.tick-t > aheadTicks || e.tick != t || p.world == nil || p.self.flying || p.self.sleeping || p.self.dead || p.javaWet(pos) {
		return a
	}
	// Both games keep "on the ground" from before for the first tick there, and the speed down of a
	// player at rest; one who was in the air starts with none.
	a.ground, a.vel[1] = e.ground, 0
	if e.ground {
		a.vel[1] = -0.08 * 0.98
	}
	a.skip = t + 1
	for i := t + 2; i <= m.tick; i++ {
		if e := &m.history[i%historyLen]; e.tick == i {
			p.stepAhead(&a, e.in)
		}
	}
	return a
}

// startPlaced follows the server's player from a place the client is only on its way to.
func (p *Player) startPlaced(pos, vel mgl64.Vec3, id int32) {
	if p.world == nil || p.self.flying || p.self.sleeping || p.javaWet(pos) {
		p.mv.ahead = ahead{}
		return
	}
	p.mv.ahead = ahead{on: true, placed: true, id: id, since: p.mv.tick, pos: pos, vel: vel, ground: p.standsAt(pos)}
}

// runLanding tells the server the floor its player landed on while the client still falls onto it: a
// step down that reaches the client after its landing would push it into the floor.
func (p *Player) runLanding(pos mgl64.Vec3) mgl64.Vec3 {
	m := &p.mv
	if m.landTicks == 0 {
		return pos
	}
	m.landTicks--
	if m.onGround || pos[1] <= m.landY || pos[1] > m.landY+1.5 || p.self.flying {
		m.landTicks = 0
		return pos
	}
	pos[1] = m.landY
	return pos
}

// moveInput is what an input made the server's player do.
type moveInput struct {
	accel        mgl64.Vec3 // of the move keys in the air
	yaw          float32
	sprint, jump bool
}

// accelOf is what the move keys of an input add to the speed.
func (p *Player) accelOf(in moveInput, ground bool) mgl64.Vec3 {
	acc := in.accel
	if in.sprint {
		acc = acc.Mul(1.3)
	}
	if ground {
		acc = acc.Mul(groundAccel * p.self.speed / 0.1)
	}
	return acc
}

// stepAhead moves the server's player by one input.
func (p *Player) stepAhead(a *ahead, in moveInput) {
	v := a.vel
	drag := p.dragOf(a.ground)
	if a.ground && in.jump {
		v[1] = 0.42
		if in.sprint {
			v = v.Add(jumpBoostVec(in.yaw))
		}
	}
	v = v.Add(p.accelOf(in, a.ground))
	if p.boxesNear(a.pos, v) {
		var got mgl64.Vec3
		got, v, a.ground = collideBedrock(p.mv.col.near[0], a.pos, v, a.ground)
		a.pos = a.pos.Add(got)
		a.vel = mgl64.Vec3{v[0] * drag[0], (v[1] - 0.08) * 0.98, v[2] * drag[2]}
		return
	}
	// A block whose shape is not known: whole blocks.
	was := a.pos
	y := was[1] + v[1]
	a.ground = false
	if v[1] <= 0 {
		for top := math.Floor(was[1] + 1e-3); top > y-1; top-- { // the first floor on the way
			if p.floorUnder(was, top-0.01) {
				if y <= top {
					y, v[1], a.ground = min(top, was[1]), 0, true
				}
				break
			}
		}
	} else if p.solidUnder(was, y+1.8) {
		y, v[1] = was[1], 0
	}
	a.pos[1] = y
	for _, i := range []int{0, 2} {
		to := a.pos
		to[i] += v[i]
		if p.fits(to) {
			a.pos = to
		} else {
			v[i] = 0
		}
	}
	a.vel = mgl64.Vec3{v[0] * drag[0], (v[1] - 0.08) * 0.98, v[2] * drag[2]}
}

// endsApart reports whether two players that go on with the same keys are at different places once both
// are through their arcs.
func (p *Player) endsApart(a, b ahead, in moveInput) bool {
	in.jump = false
	for i := 0; i < aheadTicks; i++ {
		p.stepAhead(&a, in)
		p.stepAhead(&b, in)
	}
	return a.pos.Sub(b.pos).Len() > arcsApart
}

// runAhead gives the position to tell the server in this input: its own player's while the client
// is still behind it. pos and vel are the client's.
func (p *Player) runAhead(pos, vel mgl64.Vec3, in moveInput) mgl64.Vec3 {
	m := &p.mv
	a := &m.ahead
	if !a.on {
		return p.runAir(p.runLanding(pos), vel, in)
	}
	if a.placed && !a.gone {
		a.since = m.tick
		if _, ok := p.world.Block(blockPosOf(a.pos)); !ok {
			return a.pos // no chunk there yet
		}
	}
	if m.teleported && !a.placed || m.held != nil || p.self.flying || p.self.dead || p.self.sleeping || m.gliding || p.javaWet(pos) || p.javaWet(a.pos) || p.sinksIn(a.pos) {
		*a = ahead{}
		return pos
	}
	if a.gone && !a.ground && in.jump && in.sprint {
		// The client jumped where the server's player is in the air: that one gets no sprint boost.
		p.loseBoost(in.yaw)
	}
	if m.tick != a.skip {
		p.stepAhead(a, in)
	}
	d := a.pos.Sub(pos)
	if a.gone && a.ground && m.onGround && d.Len() < 0.02 {
		*a = ahead{}
		return pos
	}
	if a.gone && m.tick-a.since > aheadTicks && a.ground == m.onGround && d.Len() < airPosOff {
		m.lift, m.liftNew = m.lift.Add(d), true
		said := a.pos
		*a = ahead{}
		return said
	}
	judge := a.gone && !a.judged && !m.fresh
	a.judged = a.judged || judge
	if m.tick-a.since > aheadTicks || judge && p.endsApart(*a, ahead{pos: pos, vel: vel, ground: m.onGround}, in) {
		m.air = airState{on: true, srv: ahead{pos: a.pos, vel: a.vel, ground: a.ground}}
		*a = ahead{}
		p.giveAir(in)
		return m.air.srv.pos
	}
	return a.pos
}
