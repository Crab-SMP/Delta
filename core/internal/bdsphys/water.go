package bdsphys

import "math"

// Water and lava. No surface height counts for being in a liquid: every block of it that the sensing box
// reaches into does, however little it holds.

// The sensing boxes: how far inside of the player's box, sideways and at feet and head. A box lower than
// twice its inset (a swimming player's, in water too) shrinks to its middle.
var (
	waterInset = Vec3{0.001, 0.401, 0.001}
	lavaInset  = Vec3{0.1, 0.4, 0.1}
)

// The sides a liquid flows to.
var sides = [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}

// closedAs is Block.Closed of each of the sides. sides[i^1] is opposite of sides[i].
var closedAs = [4]uint8{2, 1, 4, 3}

// shut reports whether the block b at x, y, z lets no liquid through its side sides[i]. Only the back of
// a stair does, and in an inner corner its second full side: a waterlogged slab, fence or leaf block lets
// it through everywhere.
func (t *tick) shut(x, y, z int, b Block, i int) bool {
	if b.Closed == 0 {
		return false
	}
	if b.Closed == closedAs[i] {
		return true
	}
	if !b.Stair {
		return false
	}
	for back := range sides {
		if closedAs[back] == b.Closed && back/2 != i/2 {
			// The stair in front turns this one into a corner.
			front := sides[back^1]
			n := t.w.Block(x+front[0], y, z+front[1])
			return n.Stair && n.Closed == closedAs[i]
		}
	}
	return false
}

// senseWater sets InWater, HeadInWater and InLava and adds the push of a flow to the velocity. It works
// on the pose the last tick left.
func (t *tick) senseWater() {
	s := t.s
	if s.Swimming || s.Crawling {
		s.SwimAmount = min(s.SwimAmount+0.1, 1)
	} else {
		s.SwimAmount = max(s.SwimAmount-0.1, 0)
	}

	waterBox, lavaBox := shrink(s.Box(), waterInset), shrink(s.Box(), lavaInset)
	water, lava := t.holds(waterBox, LiquidWater), t.holds(lavaBox, LiquidLava)
	s.InLava, s.InWater = lava, water && !lava
	s.HeadInWater = false
	if water {
		x, y, z := t.breathBlock()
		b := t.w.Block(x, y, z)
		// A waterlogged block does not count here, unlike for being in water.
		s.HeadInWater = pureLiquid(b) && b.Liquid == LiquidWater && surface(b, y) > t.breathHeight()
	}
	if !water && !lava {
		return
	}
	s.FallDistance = 0
	if s.Flying {
		return
	}
	both := waterBox
	for a := range 3 {
		both[a], both[a+3] = min(both[a], lavaBox[a]), max(both[a+3], lavaBox[a+3])
	}
	// Lava wins over water.
	if lava {
		t.push(both, LiquidLava, 0.0035)
	} else {
		t.push(both, LiquidWater, 0.014)
	}
}

// push adds the flow of the liquid in the box: the sum of the blocks' directions, at length k.
func (t *tick) push(box Box, kind Liquid, k float32) {
	var sum Vec3
	moving := false // only flowing liquid in the box or beside it pushes
	t.around(box, func(x, y, z int, b Block) bool {
		if b.Liquid != kind {
			return true
		}
		if b.Depth != 0 {
			moving = true
		}
		for _, d := range sides {
			if n := t.w.Block(x+d[0], y, z+d[1]); n.Liquid == kind && n.Depth != 0 {
				moving = true
			}
		}
		f := t.flow(x, y, z, b)
		for a := range sum {
			sum[a] += f[a]
		}
		return true
	})
	if !moving {
		return
	}
	sum = unit(sum)
	for a := range sum {
		t.s.Vel[a] += sum[a] * k
	}
}

// flow is the direction the liquid of a block runs in, of length 1 or 0.
func (t *tick) flow(x, y, z int, b Block) Vec3 {
	own := level(b)
	var f Vec3
	add := func(d [2]int, by int) {
		f[0] += float32(d[0] * by)
		f[2] += float32(d[1] * by)
	}
	for i, d := range sides {
		n := t.w.Block(x+d[0], y, z+d[1])
		switch {
		case n.Liquid == b.Liquid && !t.shut(x, y, z, b, i) && !t.shut(x+d[0], y, z+d[1], n, i^1):
			add(d, level(n)-own)
		case !n.Solid:
			// Over an edge the liquid runs down into the one below.
			if under := t.w.Block(x+d[0], y-1, z+d[1]); under.Liquid == b.Liquid {
				add(d, level(under)-own+8)
			}
		}
	}
	if b.Depth >= 8 { // falling: down as well, beside a wall
		for _, d := range sides {
			if t.w.Block(x+d[0], y, z+d[1]).Solid || t.w.Block(x+d[0], y+1, z+d[1]).Solid {
				f = unit(f)
				f[1] -= 6
				break
			}
		}
	}
	return unit(f)
}

// swimUp is the held jump key in a liquid; true when it was used up there.
func (t *tick) swimUp() bool {
	s := t.s
	// Swimming with the head out, and while the pose changes, there is no jump at all.
	if s.Swimming && !s.HeadInWater || s.SwimAmount > 0 && s.SwimAmount < 1 {
		if s.InWater {
			s.Vel[1] = 0
		}
		return true
	}
	if !s.InWater && !t.holds(shrink(s.Box(), lavaInset), LiquidLava) {
		return false
	}
	s.Vel[1] += 0.04
	return true
}

// swimControl: a swimming player's vertical velocity follows the look; the sneak key sinks in water.
func (t *tick) swimControl() {
	s := t.s
	// A held jump key takes the look's part away: the player swims straight up.
	if s.Swimming && s.InWater && !t.in.Jump {
		look := tableSin(t.in.Pitch * -0.017453292)
		k := float32(0.06)
		switch {
		case s.Flying:
			k = 1.3
		case look < -0.2:
			k = 0.085
		}
		x, y, z := t.breathBlock()
		b := t.w.Block(x, y, z)
		if look <= 0 || pureLiquid(b) || s.Flying && (!b.Air || t.in.Sneak) {
			s.Vel[1] += (look - s.Vel[1]) * k
		} else {
			s.Vel[1] = 0 // looking up with the head at the surface
		}
	}
	t.swimTrigger()
}

// swimTrigger starts and ends swimming as the server does by itself, announced or not. A start counts from
// this tick's gravity on, after swimControl.
func (t *tick) swimTrigger() {
	s := t.s
	look := -sin32(t.in.Pitch)
	x, y, z := t.breathBlock()
	air := t.w.Block(x, y, z).Air
	if !s.Swimming {
		if s.Flying || !s.HeadInWater || !s.Sprinting {
			return
		}
		above := t.w.Block(x, floor(s.Pos[1]+s.Height/2)+1, z)
		if look < 0.15 || !air && !above.Air {
			s.Swimming = true
		}
		return
	}
	if s.Sprinting {
		return
	}
	// A player who goes on moving in water stays in the pose without sprinting, unless the head is out
	// and it looks up steeply.
	c := cos32(t.in.Pitch)
	up := air && look > 0 && math.Acos(float64(c*c)) > math.Pi/4
	if m := t.in.Move; s.InWater && !up && m[0]*m[0]+m[1]*m[1] >= 0.5 {
		return
	}
	s.Swimming = false
}

// waterSpeed and lavaSpeed set t.speed.
func (t *tick) waterSpeed() {
	s := t.s
	speed, strider := t.at.UnderwaterSpeed, float32(min(t.at.DepthStrider, 3))
	switch {
	case t.at.DolphinBoost && s.Swimming:
		speed *= 2 * (strider/3*0.3 + 0.7)
	case strider > 0:
		land := t.at.Speed
		if s.Sprinting {
			land *= 1.3
		}
		if !s.OnGround {
			strider *= 0.5
		}
		speed += (land - speed) * strider / 3
	}
	t.speed = speed
}

func (t *tick) lavaSpeed() { t.speed = t.at.LavaSpeed }

// waterDrag and lavaDrag slow the velocity on all axes after the move, before gravity.
func (t *tick) waterDrag() {
	s := t.s
	h := float32(0.8)
	if s.Sprinting {
		h = 0.9
	}
	if !(t.at.DolphinBoost && s.Swimming) {
		strider := float32(min(t.at.DepthStrider, 3))
		if !s.OnGround {
			strider *= 0.5
		}
		h += (0.54600006 - h) * (strider / 3)
	}
	s.Vel[0] *= h
	s.Vel[1] *= 0.8
	s.Vel[2] *= h
}

func (t *tick) lavaDrag() {
	for a := range t.s.Vel {
		t.s.Vel[a] *= 0.5
	}
}

// A swimming player has no gravity in water, sprinting or not makes no difference.
func (t *tick) waterGravity() {
	if !t.noGravity && !t.s.Swimming && t.at.Levitation == 0 {
		t.fall(0.005)
	}
}

func (t *tick) lavaGravity() {
	if !t.noGravity && t.at.Levitation == 0 {
		t.fall(0.02)
	}
}

// climbOut lifts a player who swims against a wall with a free place above it.
func (t *tick) climbOut() {
	s := t.s
	if t.how != travelWater && t.how != travelLava || !s.Horizontal() {
		return
	}
	// Where the velocity would take the player from 0.6 above the height before the move.
	up := s.Box().shift(Vec3{s.Vel[0], t.yBefore - s.Pos[1] + 0.6 + s.Vel[1], s.Vel[2]})
	if t.wetOrBlocked(up) {
		return
	}
	s.Vel[1] = 0.3
}

// wetOrBlocked reports whether the box shares space with a liquid block (not a waterlogged one) or with a
// collision box.
func (t *tick) wetOrBlocked(b Box) bool {
	found := false
	low := b
	low[1]-- // fences reach up into the block above theirs
	t.around(low, func(x, y, z int, bl Block) bool {
		if pureLiquid(bl) && b.overlaps(Box{float32(x), float32(y), float32(z),
			float32(x + 1), float32(y + 1), float32(z + 1)}) {
			found = true
		}
		at := Vec3{float32(x), float32(y), float32(z)}
		for _, o := range t.dynamicBoxes(x, y, z, bl) {
			found = found || b.overlaps(o.shift(at))
		}
		return !found
	})
	return found
}

// pureLiquid reports whether the block is a liquid itself, not a block with water in it. A waterlogged
// block without boxes (kelp, seagrass) cannot be told apart here and counts.
func pureLiquid(b Block) bool {
	return b.Liquid != LiquidNone && !b.Solid && len(b.Boxes) == 0 &&
		(b.Kind == KindNone || b.Kind == KindBubbleUp || b.Kind == KindBubbleDown)
}

// holds reports whether a block of the liquid is among those the box reaches into.
func (t *tick) holds(b Box, kind Liquid) bool {
	found := false
	t.around(b, func(_, _, _ int, bl Block) bool {
		found = bl.Liquid == kind
		return !found
	})
	return found
}

// breathHeight is the height of the point the player breathes at, in the pose it is in.
func (t *tick) breathHeight() float32 {
	switch s := t.s; {
	case s.Height < 1:
		return s.Pos[1] + 0.4
	case s.Height < 1.6:
		return s.Pos[1] + 1.27
	default:
		return s.Pos[1] + 1.62
	}
}

func (t *tick) breathBlock() (x, y, z int) {
	return floor(t.s.Pos[0]), floor(t.breathHeight()), floor(t.s.Pos[2])
}

// shrink takes a box in by d on every side.
func shrink(b Box, d Vec3) Box {
	for a := range d {
		b[a] += d[a]
		b[a+3] -= d[a]
		if b[a+3] < b[a] {
			m := (b[a] + b[a+3]) * 0.5
			b[a], b[a+3] = m, m
		}
	}
	return b
}

// level is a liquid's depth for the flow: falling counts as full.
func level(b Block) int {
	if b.Depth >= 8 {
		return 0
	}
	return int(b.Depth)
}

// surface is the height of the top of the liquid in the block at y.
func surface(b Block, y int) float32 { return float32(y+1) - float32(level(b))/9 }

// unit gives v at length 1, or nothing when it has next to none.
func unit(v Vec3) Vec3 {
	l := sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
	if l < 1e-4 {
		return Vec3{}
	}
	return Vec3{v[0] / l, v[1] / l, v[2] / l}
}

// sinkKey: the sink key in water acts before the jump and before swim control.
func (t *tick) sinkKey() {
	if t.in.Sneak && t.s.InWater && !t.s.Flying {
		t.s.Vel[1] -= 0.04
	}
}
