package bridge

import (
	"math"

	"delta/core/internal/blocks"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/go-gl/mathgl/mgl64"
)

// Both games stop a player at blocks one axis after the other, up and down first. BDS then does x and z,
// Java the larger of the two first. Past the corner of a block that decides which way the player gets
// round it: one game slides on, the other one stops there and loses its speed. And at a block it can
// step on BDS steps from the height before the tick, Java from where it landed.
//
// The Java client only says where it ended. So its speed is worked out from its last movement and its
// keys, both games' ways are done on it, and only when Java's comes out where the client is, the
// difference to BDS's is given to the client (shiftClient). A wrong speed or an unknown block so
// changes nothing.

// collideState is the speed the player goes into the next tick with.
type collideState struct {
	known  bool
	vel    mgl64.Vec3
	ground bool
	on     bool // BDS's player goes another way than the client; vel and ground are BDS's
	ticks  int
	id     int32      // the teleport that gives the client BDS's speed
	side   mgl64.Vec3 // how much further out BDS's player stands at a block that is wider there
	extra  mgl64.Vec3 // what BDS was told beyond the client's position in the last input
	near   [2][]aabb  // the boxes around the player: BDS's, Java's
}

type aabb struct{ min, max mgl64.Vec3 }

const (
	bodyHalf    = 0.3
	bodyHeight  = 1.8
	collideEps  = 1e-6
	collideFit  = 2e-3 // the same way
	javaFit     = 5e-3 // how close Java's way must be to the client's
	collideMax  = 0.7  // more than a step apart: something else is going on
	collideLong = 40
	sideMax     = 0.13
	landMax     = 0.2
)

// assistCollide moves the client to where BDS's collisions have it. true: it did in this tick.
func (p *Player) assistCollide() bool {
	m := &p.mv
	c := &m.col
	c.side = mgl64.Vec3{}
	now, from := m.at(), m.lastPos.Sub(c.extra) // from: the client's own place, now: with what BDS is told
	move := m.pos.Sub(from)
	if m.air.on || m.ahead.on || p.self.flying || m.gliding || m.held != nil || m.teleported || p.self.sleeping || p.self.dead || m.keys&keyShift != 0 || m.shiftKey ||
		m.climb.active || m.water.active || m.slowBlk.active || p.world == nil || p.rem == nil || p.javaWet(from) || p.javaWet(now) || !p.plainGround(from) {
		*c = collideState{near: c.near, extra: c.extra}
		return false
	}
	if !c.known {
		p.collideFrom(move)
		return false
	}
	v := c.vel
	a := m.javaAccel()
	if m.sprinting {
		a = a.Mul(1.3)
	}
	if c.ground {
		a = a.Mul(groundAccel * float64(p.self.speed) / 0.1)
	}
	v = v.Add(a)
	if m.keys&keyJump != 0 && m.wasOnGround && !m.onGround && c.ground && move[1] > 0 {
		v[1] = 0.42
		if m.sprinting {
			v = v.Add(jumpBoostVec(m.yaw))
		}
	}
	if !p.boxesNear(from, v) {
		if debugMove {
			p.log.Info("MV collide unknown block", "tick", m.tick+1, "from", from)
		}
		p.collideFrom(move)
		return false
	}
	on, own := c.on, move // own: what the client's speed is after this tick
	var miss mgl64.Vec3   // how far Java's way is from the client's
	if !on {
		java, left, _ := collideJava(c.near[1], from, v, c.ground)
		if java.Sub(move).Len() > javaFit {
			if debugMove {
				p.log.Info("MV collide unlike", "tick", m.tick+1, "client", move, "java", java, "v", v, "from", from, "ground", c.ground)
			}
			p.collideFrom(move)
			if p.boxesNear(m.lastPos, now.Sub(m.lastPos)) { // v was wrong: along the way it did go
				m.col.side = standOut(m.col.near[0], m.lastPos, now)
			}
			return false
		}
		own, miss = left, move.Sub(java)
	}
	if from != m.lastPos && !p.boxesNear(m.lastPos, v) { // the client may still be a jump above it
		p.collideFrom(move)
		return false
	}
	srv, left, ground := collideBedrock(c.near[0], m.lastPos, v, c.ground)
	for i := range miss {
		if math.Abs(srv[i]-v[i]) > collideEps {
			miss[i] = 0 // a block stopped BDS's player: a hair further and it would be inside, and through it next
		}
	}
	d := srv.Add(m.lastPos).Sub(now).Add(miss)
	f := airDrag
	if m.wasOnGround {
		f = groundDrag
	}
	if !on {
		for i := range d {
			// Both stand at the block, which is wider on BDS: only BDS hears of it.
			if left[i] == 0 && own[i] == 0 && math.Abs(d[i]) < sideMax {
				c.side[i], d[i] = d[i], 0
			}
		}
		if d.Len() < collideFit && left.Sub(own).Len() < collideFit {
			// The same way.
			side := c.side
			p.collideFrom(move)
			c.known, c.side = true, side
			for _, i := range []int{0, 2} {
				if own[i] == 0 {
					c.vel[i] = 0 // a block stopped it
				}
			}
			return false
		}
	}
	c.ticks++
	if d.Len() > collideMax || m.lift.Len() > collideMax || c.ticks > collideLong {
		c.side = mgl64.Vec3{}
		p.collideFrom(move)
		return false
	}
	bf := airDrag
	if c.ground {
		bf = groundDrag
	}
	c.vel = mgl64.Vec3{left[0] * bf, (left[1] - 0.08) * 0.98, left[2] * bf}
	c.on, c.ground = true, ground
	if ground && move[1] <= 0 && math.Abs(d[1]) < landMax {
		// BDS's player is down already. The client gets there by itself; pushed, it would not land.
		c.side[1], d[1] = d[1], 0
	}
	if m.onGround && !ground && left[1] < 0 && d[1] > 0 && d[1] < landMax {
		// The client is down first: a jump off a chest is that much higher on BDS.
		c.side[1], d[1] = d[1], 0
	}
	if on && d.Len() < collideFit && m.lift.Len() < collideFit {
		c.on, c.ticks = false, 0 // the client has it
		return true
	}
	// The client gets the difference in speed once. Until it has it, each tick's difference in the
	// position is what is missing.
	var dv mgl64.Vec3
	told := false
	for _, t := range m.pending {
		told = told || t.id == c.id && c.id != 0
	}
	if !told {
		ownY := (own[1] - 0.08) * 0.98
		if m.onGround {
			ownY = -0.08 * 0.98
		}
		dv = c.vel.Sub(mgl64.Vec3{own[0] * f, ownY, own[2] * f})
		if c.side[1] != 0 {
			dv[1] = 0
		}
		g := airDrag
		if m.onGround {
			g = groundDrag
		}
		h := math.Pow(g, math.Round(max(1, min(m.tpLag, 10)))-1)
		dv[0], dv[2] = dv[0]*h, dv[2]*h
		for _, i := range []int{0, 2} {
			// The block that stopped BDS's player is about to stop the client too: taking its speed
			// away on top of that would send it back.
			if ahead := own[i] * f * max(1, min(m.tpLag, 10)); left[i] == 0 && ahead*dv[i] < 0 {
				if room, known := p.roomBeside(m.pos, i, ahead); known && !room {
					dv[i] = 0
				}
			}
		}
	}
	if debugMove {
		p.log.Info("MV collide", "tick", m.tick+1, "client", move, "srv", srv, "off", d, "dv", dv, "ticks", c.ticks, "at", m.lastPos, "v", v, "boxes", c.near[0])
	}
	// The step is from where BDS was told the player is: what it stood higher goes with it, or the
	// client ends in the floor.
	m.lift = m.lift.Add(d).Add(m.stand)
	m.stand = mgl64.Vec3{}
	m.liftNew = true
	want := m.lift
	off := p.takeStep()
	m.lift = want.Sub(off) // BDS's player is there, also where the client has no room yet
	if off != (mgl64.Vec3{}) || dv != (mgl64.Vec3{}) {
		p.moveClient(off, dv, relDX|relDY|relDZ)
		if dv != (mgl64.Vec3{}) {
			c.id = m.pending[len(m.pending)-1].id
		}
	}
	m.slowBlk = slowState{last: srv, ground: ground}
	return true
}

// takeStep is takeLift for a step up: there is room to the side once the player is up there.
func (p *Player) takeStep() mgl64.Vec3 {
	m := &p.mv
	lift := m.lift
	if lift[1] <= 0 {
		return p.takeLift()
	}
	m.lift = mgl64.Vec3{0, lift[1], 0}
	up := p.takeLift()
	rest := m.lift
	pos := m.pos
	m.pos = pos.Add(up).Add(rest)
	m.lift = mgl64.Vec3{lift[0], 0, lift[2]}
	off := p.takeLift().Add(up)
	m.pos, m.lift = pos, m.lift.Add(rest)
	return off
}

// roomBeside reports whether a player at pos gets d along a horizontal axis, by the boxes of both
// games. What it is in already does not count. known is false next to a block without boxes.
func (p *Player) roomBeside(pos mgl64.Vec3, axis int, d float64) (room, known bool) {
	var v mgl64.Vec3
	v[axis] = d
	if !p.boxesNear(pos, v) {
		return false, false
	}
	for _, boxes := range p.mv.col.near {
		if clip(boxes, pos, axis, d) != d {
			return false, true
		}
	}
	return true, true
}

// collideFrom takes the speed for the next tick from the client's own movement.
func (p *Player) collideFrom(move mgl64.Vec3) {
	m := &p.mv
	c := &m.col
	f := airDrag
	if m.wasOnGround {
		f = groundDrag
	}
	v := mgl64.Vec3{move[0] * f, (move[1] - 0.08) * 0.98, move[2] * f}
	if m.onGround {
		v[1] = -0.08 * 0.98
	}
	known := true
	if m.hCollision && move[0] != 0 && move[2] != 0 {
		known = false // stopped at a block part of the way: next tick
	}
	*c = collideState{known: known, vel: v, ground: m.onGround, near: c.near, extra: c.extra}
}

// standOut is how far BDS's player stays outside of a block that is wider there, when the client at to is
// inside of its box. Told to be in there, BDS's player would have to go through the block, and so would
// the next move worked out from there.
func standOut(boxes []aabb, from, to mgl64.Vec3) (out mgl64.Vec3) {
	if !inside(boxes, to) {
		return out
	}
	move := to.Sub(from)
	got := sweep(boxes, from, move, [3]int{1, 0, 2})
	for _, i := range []int{0, 2} {
		if d := got[i] - move[i]; math.Abs(d) < sideMax {
			out[i] = d
		}
	}
	return out
}

// inside reports whether a player at pos is in one of the boxes.
func inside(boxes []aabb, pos mgl64.Vec3) bool {
	lo := pos.Sub(mgl64.Vec3{bodyHalf, 0, bodyHalf})
	hi := pos.Add(mgl64.Vec3{bodyHalf, bodyHeight, bodyHalf})
	for _, o := range boxes {
		in := true
		for i := range pos {
			in = in && o.max[i] > lo[i]+slack(lo[i]) && o.min[i] < hi[i]-slack(hi[i])
		}
		if in {
			return true
		}
	}
	return false
}

// plainGround reports whether the ground is of the usual kind (friction, speed).
func (p *Player) plainGround(pos mgl64.Vec3) bool {
	switch p.blockName(m1(pos, -0.5)) {
	case "ice", "packed_ice", "blue_ice", "frosted_ice", "slime", "soul_sand", "honey_block":
		return false
	}
	return true
}

// boxesNear collects both games' boxes around a move. false: a block there is not known.
func (p *Player) boxesNear(pos, v mgl64.Vec3) bool {
	c := &p.mv.col
	c.near[0], c.near[1] = c.near[0][:0], c.near[1][:0]
	lo, hi := pos, pos
	for i := range pos {
		r := bodyHalf
		if i == 1 {
			r = 0
		}
		lo[i] += min(v[i], 0) - r - 0.01
		hi[i] += max(v[i], 0) + r + 0.01
	}
	lo[1] -= 0.5 // a fence reaches into the block above it
	hi[1] += bodyHeight + bdsStep
	known := true
	for x := int(math.Floor(lo[0])); x <= int(math.Floor(hi[0])); x++ {
		for z := int(math.Floor(lo[2])); z <= int(math.Floor(hi[2])); z++ {
			for y := int(math.Floor(lo[1])); y <= int(math.Floor(hi[1])); y++ {
				i, ok := p.world.Block(cube.Pos{x, y, z})
				if !ok {
					return false
				}
				bds, java, ok := p.rem.pal.Boxes(i)
				if !ok {
					known = known && p.fliesThrough(cube.Pos{x, y, z}, pos)
					continue
				}
				at := mgl64.Vec3{float64(x), float64(y), float64(z)}
				c.near[0], c.near[1] = addBoxes(c.near[0], bds, at), addBoxes(c.near[1], java, at)
			}
		}
	}
	return known
}

func addBoxes(to []aabb, bs []blocks.Box, at mgl64.Vec3) []aabb {
	for _, b := range bs {
		to = append(to, aabb{at.Add(mgl64.Vec3{b[0], b[1], b[2]}), at.Add(mgl64.Vec3{b[3], b[4], b[5]})})
	}
	return to
}

// slack is how far past a block's side a player there still stands at it. BDS's positions are float32:
// at x 1000 they are up to 0.00003 off, and a player that far inside a wall would walk on through it.
func slack(at float64) float64 { return min(collideEps+1.2e-7*math.Abs(at), 0.05) }

// clip is how far a player at pos gets along one axis.
func clip(boxes []aabb, pos mgl64.Vec3, axis int, d float64) float64 {
	lo := pos.Sub(mgl64.Vec3{bodyHalf, 0, bodyHalf})
	hi := pos.Add(mgl64.Vec3{bodyHalf, bodyHeight, bodyHalf})
	a, b := (axis+1)%3, (axis+2)%3
	for _, o := range boxes {
		if o.max[a] <= lo[a]+slack(lo[a]) || o.min[a] >= hi[a]-slack(hi[a]) || o.max[b] <= lo[b]+slack(lo[b]) || o.min[b] >= hi[b]-slack(hi[b]) {
			continue
		}
		if d > 0 && o.min[axis] >= hi[axis]-slack(hi[axis]) {
			d = min(d, max(0, o.min[axis]-hi[axis]))
		} else if d < 0 && o.max[axis] <= lo[axis]+slack(lo[axis]) {
			d = max(d, min(0, o.max[axis]-lo[axis]))
		}
	}
	return d
}

func sweep(boxes []aabb, pos, v mgl64.Vec3, order [3]int) (got mgl64.Vec3) {
	for _, i := range order {
		got[i] = clip(boxes, pos.Add(got), i, v[i])
	}
	return got
}

// stopped is what is left of a speed after a move, and whether the move ended on the ground.
func stopped(got, v mgl64.Vec3) (left mgl64.Vec3, side, ground bool) {
	left = v
	for i := range v {
		if math.Abs(got[i]-v[i]) > collideEps {
			left[i] = 0
			side = side || i != 1
			ground = ground || i == 1 && v[1] < 0
		}
	}
	return left, side, ground
}

func sideways(v mgl64.Vec3) float64 { return v[0]*v[0] + v[2]*v[2] }

// collideBedrock is a tick's move on BDS (SweptMovement, AutoStepSystem).
func collideBedrock(boxes []aabb, pos, v mgl64.Vec3, onGround bool) (got, left mgl64.Vec3, ground bool) {
	order := [3]int{1, 0, 2}
	got = sweep(boxes, pos, v, order)
	left, side, ground := stopped(got, v)
	if side && (onGround || ground) {
		up := sweep(boxes, pos, mgl64.Vec3{v[0], bdsStep, v[2]}, order)
		up[1] += clip(boxes, pos.Add(up), 1, -up[1])
		if sideways(up) > sideways(got) {
			left, _, _ = stopped(up, v) // a jump ends on the step, as in Java
			return up, left, ground
		}
	}
	return got, left, ground
}

// collideJava is a tick's move in the Java client (Entity.collide); its step height is BDS's (self.go).
func collideJava(boxes []aabb, pos, v mgl64.Vec3, onGround bool) (got, left mgl64.Vec3, ground bool) {
	order := [3]int{1, 0, 2}
	if math.Abs(v[0]) < math.Abs(v[2]) {
		order = [3]int{1, 2, 0}
	}
	got = sweep(boxes, pos, v, order)
	left, side, ground := stopped(got, v)
	if !side || !onGround && !ground {
		return got, left, ground
	}
	from := pos
	if ground {
		from[1] += got[1]
	}
	best, out := math.Inf(1), got
	for _, b := range boxes { // the lowest edge from which it gets further
		for _, y := range []float64{b.min[1], b.max[1]} {
			h := y - from[1]
			if h < 0 || h > bdsStep || h >= best {
				continue
			}
			up := sweep(boxes, from, mgl64.Vec3{v[0], h, v[2]}, order)
			if sideways(up) > sideways(got)+1e-9 {
				best = h
				up[1] += from[1] - pos[1]
				left, _, _ = stopped(up, v) // a jump ends on the step
				out = up
			}
		}
	}
	return out, left, ground
}
