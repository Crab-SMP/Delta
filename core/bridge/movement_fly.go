package bridge

import (
	"math"

	"github.com/go-gl/mathgl/mgl64"

	"delta/core/internal/blocks"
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
	accel   mgl64.Vec3 // what the keys added in the last tick
	ground  bool       // the last tick pushed it down onto a block
	stepped bool       // the last tick was a step up

	client mgl64.Vec3 // the client's own position in the last tick
	off    mgl64.Vec3 // from there to the position the server hears
	// rise is the off of a client that flies along. Java drops a speed up or down under 0.003, BDS glides
	// on for some thousandths and then swings around the height it hears.
	rise float64

	wait   int32      // the teleport on its way to the client
	given  mgl64.Vec3 // what it moves the client by
	waited int        // ticks since
	tries  int        // teleports in a row
}

const (
	flyAccel  = 0.98 // of the fly speed, a tick
	flyEps    = 2e-3 // blocks; float32 positions and the speeds under 0.003 that Java drops stay below
	flyVelEps = 5e-3
	flyMaxOff = 1.2 // a difference larger than this is not one of these cases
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
	if f.wait != 0 {
		return
	}
	// A step up made while sinking ends on the ground, with its friction. A hovering player's speed up
	// or down is rounding noise for BDS, so that would be left to chance: it hears a little more height
	// before a step, which gives it a speed up.
	if next := *f; math.Abs(f.vel[1]) < flyEps {
		if _, _, ok := p.stepFlight(p.mv.at(), &next, f.accel); ok && next.stepped {
			f.rise += stepRise - min(f.vel[1], 0)
			f.vel[1] = stepRise
		}
	}
	f.off = mgl64.Vec3{0, f.rise, 0}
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
	}
	srv := *f
	srv.accel = p.flightAccel()
	to, hit, ok := p.stepFlight(m.lastPos, &srv, srv.accel)
	srv.client, srv.off = client, to.Sub(client)
	if !ok || srv.off.Len() > 4*flyMaxOff || srv.waited > flyWait || srv.tries > flyTries {
		p.endFlight()
		return
	}
	if f.wait != 0 {
		srv.waited++
		*f = srv
		return
	}
	own := mul(move, p.dragOf(false)) // the client's speed
	if m.hCollision {
		for _, i := range []int{0, 2} { // at a block that speed is gone
			if v := f.vel[i] + srv.accel[i]; math.Abs(move[i]) < math.Abs(v)-flyEps {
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
	if d.Len() < flyEps && dv.Len() < flyVelEps || f.tries == 0 && !hit && !m.hCollision {
		// Together. The client's speed counts, but for what Java drops of a small one up or down.
		srv.tries = 0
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
	if d.Len() > flyMaxOff {
		p.endFlight()
		return
	}
	// Both players at the tick the client gets it.
	then, thenPos, clientPos := srv, to, client
	for i := 0; i < m.lagTicks(); i++ {
		thenPos, _, _ = p.stepFlight(thenPos, &then, srv.accel)
		clientPos, own = p.stepJava(clientPos, own, srv.accel)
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
	boxes, _, ok := p.boxesNear(pos, mgl64.Vec3{})
	if !ok || p.mv.onGround {
		return 0
	}
	return max(0, hoverRise+sweep(playerBox(pos), mgl64.Vec3{0, -2 * hoverRise, 0}, boxes, 1)[1])
}

// flightAccel is what the keys add to a flying player's speed in a tick.
func (p *Player) flightAccel() mgl64.Vec3 {
	m := &p.mv
	speed := float64(p.self.flySpeed)
	if speed <= 0 {
		speed = 0.05
	}
	k := speed * flyAccel
	if m.sprinting {
		k *= 2
	}
	if !m.sprinting && m.wasSprinting && m.srvSprint {
		k *= 0.70 // cutSprint, sendInput
	}
	keys := m.keys
	m.keys &^= keyShift // flying does not slow down with it
	a := m.inputAccel().Mul(k / moveAccel)
	m.keys = keys
	if m.keys&keyJump != 0 {
		a[1] += 3 * speed
	}
	if m.keys&keyShift != 0 {
		a[1] -= 3 * speed
	}
	return a
}

// stepFlight moves BDS's flying player on by a tick. hit: a block was in the way; ok is false when it met
// a block whose boxes are not known.
func (p *Player) stepFlight(pos mgl64.Vec3, f *flightState, accel mgl64.Vec3) (to mgl64.Vec3, hit, ok bool) {
	v := f.vel.Add(accel)
	drag := airDrag
	if f.ground {
		drag = groundDrag
	}
	boxes, _, ok := p.boxesNear(pos, v)
	if !ok {
		return pos, false, false
	}
	at := playerBox(pos)
	f.stepped = false
	got := sweep(at, v, boxes, 1, 0, 2)
	f.ground = v[1] < 0 && got[1] != v[1]
	if got[0] != v[0] || got[2] != v[2] {
		var low []blocks.Box // what begins above the head does not stop the step, only its end
		for _, o := range boxes {
			if o[1] < at[4] {
				low = append(low, o)
			}
		}
		up := sweep(at, mgl64.Vec3{v[0], bdsStep, v[2]}, low, 1, 0, 2)
		down := sweep(moved(at, up), mgl64.Vec3{0, -up[1], 0}, low, 1)
		up[1] += down[1]
		if up[0]*up[0]+up[2]*up[2] > got[0]*got[0]+got[2]*got[2]+1e-9 && !overlaps(moved(at, up), boxes) {
			got = up
			f.stepped, f.ground = true, v[1] < 0
		}
	}
	for i := range v {
		if got[i] != v[i] {
			v[i], hit = 0, true
		}
	}
	f.vel = mgl64.Vec3{v[0] * drag, v[1] * flyDrag, v[2] * drag}
	return pos.Add(got), hit, true
}

// stepJava moves the Java client's flying player on by a tick.
func (p *Player) stepJava(pos, vel, accel mgl64.Vec3) (to, left mgl64.Vec3) {
	v := vel.Add(accel)
	_, boxes, _ := p.boxesNear(pos, v)
	axes := []int{1, 0, 2}
	if math.Abs(v[2]) > math.Abs(v[0]) {
		axes = []int{1, 2, 0}
	}
	got := sweep(playerBox(pos), v, boxes, axes...)
	for _, i := range []int{0, 2} {
		if got[i] != v[i] {
			v[i] = 0
		}
	}
	return pos.Add(got), mul(v, p.dragOf(false))
}

// playerBox is a standing player's box at a feet position.
func playerBox(pos mgl64.Vec3) blocks.Box {
	return blocks.Box{pos[0] - 0.3, pos[1], pos[2] - 0.3, pos[0] + 0.3, pos[1] + 1.8, pos[2] + 0.3}
}

func moved(b blocks.Box, d mgl64.Vec3) blocks.Box {
	for i := range d {
		b[i] += d[i]
		b[i+3] += d[i]
	}
	return b
}

// sweep moves a box by d, one axis after the other, and returns how far it gets.
func sweep(b blocks.Box, d mgl64.Vec3, boxes []blocks.Box, axes ...int) mgl64.Vec3 {
	var got mgl64.Vec3
	for _, i := range axes {
		s, j, k := d[i], (i+1)%3, (i+2)%3
		for _, o := range boxes {
			if b[j+3] <= o[j]+boxEps || b[j] >= o[j+3]-boxEps || b[k+3] <= o[k]+boxEps || b[k] >= o[k+3]-boxEps {
				continue
			}
			if s > 0 && b[i+3] <= o[i]+boxEps {
				s = min(s, max(0, o[i]-b[i+3]))
			} else if s < 0 && b[i] >= o[i+3]-boxEps {
				s = max(s, min(0, o[i+3]-b[i]))
			}
		}
		got[i] = s
		b[i] += s
		b[i+3] += s
	}
	return got
}

// overlaps reports whether a box is inside one of the others.
func overlaps(b blocks.Box, boxes []blocks.Box) bool {
	for _, o := range boxes {
		if b[0] < o[3]-boxEps && b[3] > o[0]+boxEps && b[1] < o[4]-boxEps && b[4] > o[1]+boxEps && b[2] < o[5]-boxEps && b[5] > o[2]+boxEps {
			return true
		}
	}
	return false
}

// boxesNear are the collision boxes a player can meet when it moves by v or steps up, as BDS and as Java
// have them. ok is false when the boxes of a block there are not known.
func (p *Player) boxesNear(pos, v mgl64.Vec3) (bedrock, java []blocks.Box, ok bool) {
	b := playerBox(pos)
	for i := range v {
		b[i] += min(v[i], 0) - boxEps
		b[i+3] += max(v[i], 0) + boxEps
	}
	b[1]-- // fences and walls are 1.5 high
	b[4] = max(b[4], pos[1]+1.8+bdsStep)
	for y := math.Floor(b[1]); y <= b[4]; y++ {
		for x := math.Floor(b[0]); x <= b[3]; x++ {
			for z := math.Floor(b[2]); z <= b[5]; z++ {
				i, known := p.world.Block(blockPosOf(mgl64.Vec3{x + 0.5, y + 0.5, z + 0.5}))
				if !known {
					return nil, nil, false
				}
				bs, js, known := p.rem.pal.Boxes(i)
				if !known {
					return nil, nil, false
				}
				for _, o := range bs {
					bedrock = append(bedrock, moved(o, mgl64.Vec3{x, y, z}))
				}
				for _, o := range js {
					java = append(java, moved(o, mgl64.Vec3{x, y, z}))
				}
			}
		}
	}
	return bedrock, java, true
}
