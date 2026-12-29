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
// So the bridge moves the server's player itself (stepFlight) and, where a block was involved and the
// client ended up elsewhere, takes its place and moves the client there. The client gets that some
// ticks later; until it flies along again the server hears the place worked out here.

// flightState is the server's player in flight.
type flightState struct {
	known  bool
	vel    mgl64.Vec3 // its speed at the end of the last tick
	ground bool       // the last tick pushed it down onto a block
	active int        // for how many ticks the client has been somewhere else
	// rise is added to the height the server hears. Java drops a speed up or down under 0.003, BDS glides
	// on for some thousandths and then swings around the height it hears; whether it moved down last
	// decides if a step up ends on the ground (its friction).
	rise float64
}

const (
	flyAccel   = 0.98 // of the fly speed, a tick
	flyEps     = 2e-3 // blocks; float32 positions and the speeds under 0.003 that Java drops stay below
	flyMaxOff  = 1.2  // a difference larger than this is not one of these cases
	flyMaxTick = 40
	boxEps     = 1e-4 // BDS counts in float32
	hoverRise  = 1e-4
)

// assistFlight runs before the input is made.
func (p *Player) assistFlight() {
	p.followFlight()
	if f := &p.mv.flight; f.known {
		if h := p.hoverRise(); h != 0 {
			f.rise = max(f.rise, h)
		}
	}
}

// followFlight compares the client's move with what BDS makes of it.
func (p *Player) followFlight() {
	m := &p.mv
	f := &m.flight
	move := m.at().Sub(m.lastPos) // the rise is the same in both
	if !p.self.flying || m.flyChange != 0 || m.gliding || m.held != nil || m.teleported || p.self.sleeping || p.self.dead ||
		p.world == nil || p.rem == nil || p.self.mode == GameSpectator {
		*f = flightState{}
		return
	}
	for _, t := range m.pending {
		if t.absolute {
			*f = flightState{}
			return
		}
	}
	if !f.known {
		*f = flightState{known: true, vel: mgl64.Vec3{move[0] * airDrag, move[1] * flyDrag, move[2] * airDrag}}
		return
	}
	accel := p.flightAccel()
	srv := *f
	to, hit, ok := p.stepFlight(m.lastPos, &srv, accel)
	d := to.Sub(m.at())
	if !ok || d.Len() > flyMaxOff || f.active > flyMaxTick {
		*f = flightState{}
		return
	}
	if d.Len() < flyEps || f.active == 0 && !hit && !m.hCollision {
		// Together. The client's speed counts, but for what Java drops of a small one up or down.
		if f.active > 0 && len(m.pending) > 0 {
			f.vel, f.ground = srv.vel, srv.ground
			f.active++
			return
		}
		srv.active = 0
		if d[0]*d[0]+d[2]*d[2] >= flyEps*flyEps {
			srv.vel[0], srv.vel[2], srv.ground = move[0]*airDrag, move[2]*airDrag, false
		}
		if srv.rise += d[1]; math.Abs(d[1]) >= 5*flyEps || math.Abs(srv.rise) > 0.03 {
			srv.rise = 0
			if math.Abs(d[1]) >= 5*flyEps {
				srv.vel[1] = move[1] * flyDrag
			}
		}
		*f = srv
		return
	}
	srv.active = f.active + 1
	*f = srv
	// The speed the client has to have when it gets this: after the ticks until then.
	pos, then := to, srv
	for i := 1; i < int(math.Round(max(1, min(m.tpLag, 10)))); i++ {
		if pos, _, ok = p.stepFlight(pos, &then, accel); !ok {
			break
		}
	}
	if debugMove {
		p.rem.log.Debug("FLY moved", "tick", m.tick+1, "d", d, "vel", then.vel, "srvvel", srv.vel, "ground", srv.ground, "active", srv.active)
	}
	p.moveClient(d, then.vel, 0)
	m.hCollision = false
}

// hoverRise: BDS leaves a player 0.00001 above a block and pulls it towards the height it hears. Hearing
// the exact top of the block it pulls the flying player onto it, and that tick has the friction of the
// ground. So right above a block it hears a little more.
func (p *Player) hoverRise() float64 {
	m := &p.mv
	if m.onGround {
		return 0
	}
	boxes, ok := p.boxesNear(m.pos, mgl64.Vec3{})
	if ok && sweep(playerBox(m.pos), mgl64.Vec3{0, -2 * hoverRise, 0}, boxes, 1)[1] > -hoverRise {
		return hoverRise
	}
	return 0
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
	boxes, ok := p.boxesNear(pos, v)
	if !ok {
		return pos, false, false
	}
	at := playerBox(pos)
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
			f.ground = v[1] < 0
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

// boxesNear are BDS's collision boxes a player can meet when it moves by v or steps up. ok is false when
// the boxes of a block there are not known.
func (p *Player) boxesNear(pos, v mgl64.Vec3) (out []blocks.Box, ok bool) {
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
					return nil, false
				}
				bs, _, known := p.rem.pal.Boxes(i)
				if !known {
					return nil, false
				}
				for _, o := range bs {
					out = append(out, moved(o, mgl64.Vec3{x, y, z}))
				}
			}
		}
	}
	return out, true
}
