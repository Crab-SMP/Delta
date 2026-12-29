package bridge

import (
	"math"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/go-gl/mathgl/mgl64"

	"delta/core/internal/bdsphys"
)

// Flying against blocks. In the open the two games fly the same. At a block they do not:
//   - BDS lets a flying player step up (AutoStepSystem: whenever a wall stopped it sideways, on the
//     ground or not): 0.5625 up, over, and down again, from the height it had before the tick. Its
//     speed up or down is gone after that. The Java client stays at the wall.
//   - BDS resolves a move in the order Y, X, Z, Java the longer sideways axis first: at a corner one
//     slides past where the other one stops.
//   - Some blocks have other boxes (chests, panes, walls, anvils).
//
// So the bridge moves the server's player itself (stepFlight). Where the client ended up elsewhere it gets
// one teleport: the difference between the two games' players at the tick it arrives in. Until the client
// has it the inputs say where the server's player is; then the two are compared again.

// flightState is the server's player in flight.
type flightState struct {
	known   bool
	vel     mgl64.Vec3 // its speed at the end of the last tick
	in      moveInput  // the last tick's
	sign    float64    // of the tiny move sent without keys
	body    bdsphys.State
	ground  bool // the last tick pushed it down onto a block
	stepped bool // the last tick was a step up

	client mgl64.Vec3 // the client's own position in the last tick
	off    mgl64.Vec3 // from there to the position the server hears
	// rise is the off of a client that flies along. Java drops a speed up or down under 0.003, BDS glides
	// on for some thousandths and then swings around the height it hears.
	rise float64

	wait   int32      // the teleport on its way to the client
	given  mgl64.Vec3 // what it moves the client by
	waited int        // ticks since
	tries  int        // teleports in a row
	hold   bool       // the client is a little off: only the inputs make up for it
	settle int        // ticks until the client's place and speed count again
}

const (
	flyAccel  = 0.98 // of the fly speed, a tick
	flyEps    = 2e-3 // blocks; float32 positions and the speeds under 0.003 that Java drops stay below
	flyVelEps = 5e-3
	flySmall  = 0.02 // blocks (a tick): not worth a teleport
	flyMaxOff = 1.2  // a difference larger than this is not one of these cases
	flyTries  = 10
	flyWait   = 40   // ticks
	boxEps    = 1e-4 // BDS counts in float32
	hoverRise = 1e-4
	stepRise  = 2e-4
)

// assistFlight runs before the input is made.
func (p *Player) assistFlight() {
	p.followFlight()
	f := &p.mv.flight
	if !f.known {
		return
	}
	h := p.hoverRise(p.mv.at())
	f.rise += h
	f.off[1] += h
	// A step up made while sinking ends on the ground, with its friction. A hovering player's speed up
	// or down is rounding noise for BDS, so that would be left to chance: it hears a little more height
	// before a step, which gives it a speed up.
	if next := *f; math.Abs(f.vel[1]) < flyEps {
		if _, _, ok := p.stepFlight(p.mv.at(), &next, f.in); ok && next.stepped {
			up := stepRise - min(f.vel[1], 0)
			f.rise += up
			f.off[1] += up
			f.vel[1] = stepRise
		}
	}
	if f.wait == 0 && !f.hold && f.settle == 0 {
		f.off = mgl64.Vec3{0, f.rise, 0}
	}
}

// endFlight forgets the server's player. What the client has not got yet stays an offset of its teleport.
func (p *Player) endFlight() {
	m := &p.mv
	f := m.flight
	m.flight = flightState{}
	for i := range m.pending {
		if t := &m.pending[i]; f.wait != 0 && t.id == f.wait && !m.pending[len(m.pending)-1].absolute {
			t.offset, t.given = f.off, f.given
			m.pos = m.pos.Add(f.off)
			p.self.pos = m.pos
		}
	}
}

// followFlight compares the client's move with what BDS makes of it.
func (p *Player) followFlight() {
	m := &p.mv
	f := &m.flight
	if !p.self.flying || m.flyChange != 0 || m.gliding || m.held != nil || m.teleported || p.self.sleeping || p.self.dead ||
		p.world == nil || p.rem == nil || p.self.mode == GameSpectator {
		p.endFlight()
		return
	}
	waiting := false
	for _, t := range m.pending {
		if t.absolute {
			p.endFlight()
			return
		}
		waiting = waiting || t.id == f.wait
	}
	client := m.at().Sub(f.off)
	if !f.known {
		*f = flightState{known: true, client: client, vel: mul(client.Sub(m.lastPos), p.dragOf(false))}
		return
	}
	move := client.Sub(f.client)
	if len(m.pending) == 0 {
		// Another teleport that came sooner or later than reckoned (startDrift).
		client = client.Sub(m.lift)
	}
	m.lift = mgl64.Vec3{}
	if f.wait != 0 && !waiting { // the client has it
		move = move.Sub(f.given)
		f.wait = 0
		if m.fresh {
			// Its own step took it back to the place it last sent, so it said nothing: it looks a step
			// behind now, and the next input shows two steps.
			f.settle = 3
		}
	}
	srv := *f
	srv.in, srv.sign = p.flightInput(), float64(m.glideSign)
	accel := p.flightAccel(srv.in)
	to, hit, ok := p.stepFlight(m.lastPos, &srv, srv.in)
	srv.client, srv.off = client, to.Sub(client)
	if !ok && f.wait == 0 && !f.hold && f.settle == 0 {
		// An unknown block (scaffolding): flown past as if it were not there, at the same height as before.
		next := flightState{known: true, client: client, vel: mul(move, p.dragOf(false)), in: srv.in, rise: f.rise}
		if math.Abs(move[1]) < 1e-9 && math.Abs(f.vel[1]) < 2*flyEps {
			next.rise += f.vel[1]
			next.vel[1] = f.vel[1] * flyDrag
		}
		if math.Abs(next.rise) > 0.03 {
			next.rise = 0
		}
		next.off = mgl64.Vec3{0, next.rise, 0}
		*f = next
		return
	}
	if !ok && f.wait == 0 && f.settle == 0 || srv.off.Len() > 4*flyMaxOff || srv.waited > flyWait || srv.tries > flyTries {
		p.endFlight()
		return
	}
	if f.wait != 0 {
		srv.waited++
		*f = srv
		return
	}
	if srv.settle = max(0, f.settle-1); srv.settle > 0 {
		*f = srv
		return
	}
	own := mul(move, p.dragOf(false)) // the client's speed
	if m.hCollision {
		for _, i := range []int{0, 2} { // at a block that speed is gone
			if v := f.vel[i] + accel[i]; math.Abs(move[i]) < math.Abs(v)-flyEps {
				own[i] = 0
			}
		}
	}
	d, dv := srv.off.Sub(mgl64.Vec3{0, f.rise, 0}), srv.vel.Sub(own)
	for i := range dv {
		if srv.vel[i] == 0 && math.Abs(d[i]) < flyEps || i == 1 && math.Abs(dv[i]) < flyVelEps {
			dv[i] = 0 // both stopped at the block
		}
	}
	if d.Len() < flyEps && dv.Len() < flyVelEps || f.tries == 0 && !f.hold && !hit && !m.hCollision {
		// Together. The client's speed counts, but for what Java drops of a small one up or down.
		srv.tries, srv.hold = 0, false
		if d[0]*d[0]+d[2]*d[2] >= flyEps*flyEps || dv[0]*dv[0]+dv[2]*dv[2] >= flyVelEps*flyVelEps {
			srv.vel[0], srv.vel[2], srv.ground = own[0], own[2], false
		}
		if srv.rise += d[1]; math.Abs(d[1]) >= 5*flyEps || math.Abs(srv.rise) > 0.03 {
			srv.rise = 0
			if math.Abs(d[1]) >= 5*flyEps {
				srv.vel[1] = own[1]
			}
		}
		srv.off = mgl64.Vec3{0, srv.rise, 0}
		*f = srv
		return
	}
	if d.Len() < flySmall && dv.Len() < flySmall {
		srv.tries, srv.hold = 0, true
		*f = srv
		return
	}
	srv.hold = false
	if d.Len() > flyMaxOff {
		p.endFlight()
		return
	}
	// Both players at the tick the client gets it.
	then, thenPos, clientPos := srv, to, client
	for i := 0; i < m.lagTicks(); i++ {
		next := then
		at, _, ok := p.stepFlight(thenPos, &next, srv.in)
		if !ok {
			break // an unknown block: as far apart as they are here
		}
		then, thenPos = next, at
		clientPos, own = p.stepJava(clientPos, own, accel)
	}
	srv.given, srv.waited, srv.rise = thenPos.Sub(clientPos), 0, 0
	srv.tries++
	srv.wait = p.sendPositionVel(srv.given, then.vel.Sub(own), 0, 0, relX|relY|relZ|relYaw|relPitch|relDX|relDY|relDZ)
	m.pending = append(m.pending, pendingTeleport{id: srv.wait, tick: m.tick + 1})
	*f = srv
	if debugMove {
		p.rem.log.Debug("MV flight moved", "tick", m.tick+1, "d", d, "dv", dv, "given", srv.given, "ground", srv.ground, "try", srv.tries)
	}
}

// hoverRise: BDS leaves a player 0.00001 above a block and pulls it towards the height it hears. Hearing
// the exact top of the block it pulls the flying player onto it, and that tick has the friction of the
// ground. So right above a block it hears a little more.
func (p *Player) hoverRise(pos mgl64.Vec3) float64 {
	if p.mv.onGround || !p.boxesNear(pos, mgl64.Vec3{}) {
		return 0
	}
	return max(0, hoverRise+clip(p.mv.col.near[0], pos, 1, -2*hoverRise))
}

// flightAccel is what the keys add to a flying player's speed in a tick.
func (p *Player) flightAccel(in moveInput) mgl64.Vec3 {
	speed := float64(p.self.flySpeed)
	if speed <= 0 {
		speed = 0.05
	}
	k := speed * flyAccel
	if in.sprint {
		k *= 2
	}
	a := accelTo(in.move, in.yaw).Mul(k / moveAccel)
	if in.up {
		a[1] += 3 * speed
	}
	if in.down {
		a[1] -= 3 * speed
	}
	return a
}

// flightInput is what the server's flying player is told in this tick.
func (p *Player) flightInput() moveInput {
	m := &p.mv
	in := m.goesOn()
	in.sneak = false // flying does not slow down with it
	in.up, in.down = m.keys&keyJump != 0, m.keys&keyShift != 0
	if !m.sprinting && m.wasSprinting && m.srvSprint {
		in.move[0], in.move[1] = in.move[0]*cutInput, in.move[1]*cutInput // cutSprint, sendInput
	}
	return in
}

// stepFlight moves BDS's flying player on by a tick. hit: a block was in the way; ok is false when it met
// a block whose boxes are not known.
func (p *Player) stepFlight(pos mgl64.Vec3, f *flightState, in moveInput) (to mgl64.Vec3, hit, ok bool) {
	if in.move == ([2]float64{}) {
		// Not quite none, each time the other way (sendInput).
		if f.sign >= 0 {
			f.sign = -1
		} else {
			f.sign = 1
		}
		in.move[0] = 0.0101 * f.sign
	}
	ok = p.boxesNear(pos, f.vel.Add(p.flightAccel(in)))
	p.stepBDS(bdsBody{&pos, &f.vel, &f.ground, &f.body}, in)
	s := &f.body
	f.stepped = s.Stepped
	return pos, s.CollidedX || s.CollidedY || s.CollidedZ, ok
}

// fliesThrough: powder snow and scaffolding have no boxes in the table, as those depend on the player. A
// flying one that comes from the side goes through them in both games; on top of them it is not that simple.
func (p *Player) fliesThrough(at cube.Pos, pos mgl64.Vec3) bool {
	if !p.self.flying || float64(at[1]+1) <= pos[1] {
		return false
	}
	name := p.blockName(mgl64.Vec3{float64(at[0]) + 0.5, float64(at[1]) + 0.5, float64(at[2]) + 0.5})
	return name == "powder_snow" || name == "scaffolding"
}

// stepJava moves the Java client's flying player on by a tick.
func (p *Player) stepJava(pos, vel, accel mgl64.Vec3) (to, left mgl64.Vec3) {
	v := vel.Add(accel)
	p.boxesNear(pos, v)
	order := [3]int{1, 0, 2}
	if math.Abs(v[0]) < math.Abs(v[2]) {
		order = [3]int{1, 2, 0}
	}
	got := sweep(p.mv.col.near[1], pos, v, order)
	left, _, _ = stopped(got, v)
	left[1] = v[1] // Java keeps it in flight
	return pos.Add(got), mul(left, p.dragOf(false))
}
