package bdsphys

// What blocks do to a player beside stopping him: slowing, bouncing, honey, bubble columns.

const (
	// insideBy is how far the box has to reach into a block's cell to be inside of the block. The whole
	// cell counts, whatever the block's boxes are.
	insideBy = 0.001
	// bounceFrom is the slowest fall or climb that bounces.
	bounceFrom = 0.080000117
	// headAbove is how far over the feet the game's own position of a player is.
	headAbove = float32(1.62)
)

// slowMove applies the slowing of the blocks touched last tick to t.move: the move is cut and nothing of
// the velocity is carried on.
func (t *tick) slowMove() {
	s := t.s
	if !s.Slowed {
		return
	}
	for a := range t.move {
		t.move[a] *= s.Slow[a]
	}
	s.Vel, s.Slow, s.Slowed = Vec3{}, Vec3{}, false
}

// slow takes a block's slowing for the next tick. Of several the slowest on each axis counts.
func (t *tick) slow(m Vec3) {
	s := t.s
	if s.Flying && t.at.Creative {
		return
	}
	s.FallDistance = 0
	if !s.Slowed {
		s.Slowed, s.Slow = true, m
		return
	}
	for a := range m {
		s.Slow[a] = min(s.Slow[a], m[a])
	}
}

// bounceOf is the part of a fall a block gives back. Below zero it takes away the player's own bounce.
func bounceOf(k Kind) float32 {
	switch k {
	case KindSlime:
		return 1
	case KindBed:
		return 0.75
	case KindHoney:
		return -1
	}
	return 0
}

// bounce gives back velocity after a move that met something: from the player's own bounciness on every
// axis, from slime and beds after a fall. t.velIn is the velocity before the collision took it.
func (t *tick) bounce() {
	s, v := t.s, t.velIn
	s.Bounced = Vec3{}
	if s.Sneaking {
		return
	}
	var out Vec3
	fast := s.CollidedY && abs(v[1]) >= bounceFrom
	if k := t.at.Bounciness; k != 0 {
		if s.CollidedX {
			out[0] = -v[0] * k
		}
		if s.CollidedZ {
			out[2] = -v[2] * k
		}
		if s.CollidedY && (v[1] >= 0 || fast) {
			out[1] = -v[1] * k
		}
	}
	if fast && v[1] < 0 {
		// Everything on the way of the move counts: a player that slid off the block it landed on bounces too.
		way := t.start
		for a := range 3 {
			way[a] += min(t.asked[a], 0)
			way[a+3] += max(t.asked[a], 0)
		}
		if b, ok := t.standingOn(way); ok {
			switch k := bounceOf(b.Kind); {
			case k == -1 && out[1] > 0:
				out[1] = 0
			case k != 0:
				out[1] = max(out[1], k*-v[1])
			}
		}
	}
	for a := range out {
		s.Vel[a] += out[a]
	}
	s.Bounced = out
}

// standingOn gives the block stood on: of the boxes sideways within area whose middle is at least 0.2 below
// the feet the highest one, of equally high ones the nearest sideways. So a carpet does not count and the
// block under it does.
func (t *tick) standingOn(area Box) (found Block, ok bool) {
	b := t.s.Box()
	at := b[1] - 0.2
	mid := b.feet()
	var gap, far float32
	t.around(Box{area[0], at - 1.5, area[2], area[3], at, area[5]}, func(x, y, z int, bl Block) bool {
		for _, o := range t.dynamicBoxes(x, y, z, bl) {
			o = o.shift(Vec3{float32(x), float32(y), float32(z)})
			if o[0] >= area[3] || o[3] <= area[0] || o[2] >= area[5] || o[5] <= area[2] {
				continue
			}
			g := at - (o[1]+o[4])*0.5
			if g < 0 {
				continue
			}
			dx, dz := (o[0]+o[3])*0.5-mid[0], (o[2]+o[5])*0.5-mid[2]
			if d := dx*dx + dz*dz; !ok || g < gap || g == gap && d < far {
				found, ok, gap, far = bl, true, g, d
			}
		}
		return true
	})
	return found, ok
}

// standsOn gives the block whose slime or honey drags a player on the ground: of the blocks with a box that
// reaches from below to above the point 0.2 under the feet, sideways within the player, the one with the
// highest top, of equally high ones the nearest. Another choice than the one a bounce makes (standingOn).
func (t *tick) standsOn() (found Block, ok bool) {
	b := t.s.Box()
	at := b[1] - 0.2
	mid := b.feet()
	var top, far float32
	t.around(Box{b[0], at - 1, b[2], b[3], at, b[5]}, func(x, y, z int, bl Block) bool {
		for _, o := range t.dynamicBoxes(x, y, z, bl) {
			o = o.shift(Vec3{float32(x), float32(y), float32(z)})
			if o[0] >= b[3] || o[3] <= b[0] || o[2] >= b[5] || o[5] <= b[2] || o[1] >= at || o[4] <= at {
				continue
			}
			dx, dy, dz := (o[0]+o[3])*0.5-mid[0], (o[1]+o[4])*0.5-at, (o[2]+o[5])*0.5-mid[2]
			if d := dx*dx + dy*dy + dz*dz; !ok || o[4] > top || o[4] == top && d < far {
				found, ok, top, far = bl, true, o[4], d
			}
		}
		return true
	})
	return found, ok
}

// insideBlocks is the end of the tick: what the blocks the player is inside of do, then the drag of slime
// and honey under the feet.
func (t *tick) insideBlocks() {
	s := t.s
	b := s.Box()
	for a := range 3 {
		b[a] += insideBy
		b[a+3] -= insideBy
	}
	web, other := false, false
	t.around(b, func(x, y, z int, bl Block) bool {
		switch bl.Kind {
		case KindWeb:
			web = true
			t.slow(Vec3{0.25, 0.05, 0.25})
		case KindPowderSnow:
			other = true
			t.slow(Vec3{0.9, 1.5, 0.9})
		case KindBerryBush:
			other = true
			t.slow(Vec3{0.8, 0.75, 0.8})
		case KindHoney:
			t.honey(x, y, z)
		case KindBubbleUp, KindBubbleDown:
			t.bubble(bl.Kind == KindBubbleDown, t.w.Block(x, y+1, z).Air)
		}
		return true
	})
	// Weaving only changes a web, and not when powder snow or a bush slows as well.
	if web && !other && t.at.Weaving && s.Slowed {
		s.Slow = Vec3{0.5, 0.25, 0.5}
	}
	if !s.OnGround || s.Sneaking || s.Vel[1] >= 0.1 {
		return
	}
	if on, ok := t.standsOn(); ok && (on.Kind == KindSlime || on.Kind == KindHoney) {
		k := abs(s.Vel[1])*0.2 + 0.4
		s.Vel[0] *= k
		s.Vel[2] *= k
	}
}

// honey drags sideways, once for each honey block the player is inside of, and limits the fall. Sliding
// down a side takes the fall distance away. The game measures that from the head, not the feet.
func (t *tick) honey(x, y, z int) {
	s := t.s
	s.Vel[0] *= 0.4
	s.Vel[2] *= 0.4
	s.Vel[1] = max(s.Vel[1], -0.12)
	side := s.Width*0.5 + 0.43125001
	if s.Pos[1]+headAbove <= float32(y)+0.9375 && s.Vel[1] < 0 &&
		(abs(float32(x)+0.5-s.Pos[0]) > side || abs(float32(z)+0.5-s.Pos[2]) > side) {
		s.FallDistance = 0
	}
}

// bubble pushes up or drags down, harder and farther at the top of a column.
func (t *tick) bubble(down, top bool) {
	s := t.s
	if s.Flying {
		return
	}
	switch {
	case down && top:
		s.Vel[1] = max(-0.9, s.Vel[1]-0.03)
	case down:
		s.Vel[1] = max(-0.3, s.Vel[1]-0.03)
	case top:
		s.Vel[1] = min(1.8, s.Vel[1]+0.1)
	default:
		s.Vel[1] = min(0.7, s.Vel[1]+0.06)
	}
	s.FallDistance = 0
}

// dynamicBoxes gives a block's boxes for this player, in the block.
func (t *tick) dynamicBoxes(x, y, z int, b Block) []Box {
	if b.Kind == KindScaffolding || b.Kind == KindPowderSnow {
		return t.climbBoxes(x, y, z, b)
	}
	return b.Boxes
}
