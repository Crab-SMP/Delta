package bdsphys

import "math"

func sqrt(v float32) float32 { return float32(math.Sqrt(float64(v))) }

// gather collects the boxes the move can meet, a step up and a step down included.
func (t *tick) gather() {
	b, h := t.start, t.at.StepHeight
	for a, v := range t.move {
		if v < 0 {
			b[a] += v
		} else {
			b[a+3] += v
		}
	}
	b[1] -= 1 + h // fences are higher than their block
	b[4] += h
	t.boxes = t.boxesIn(t.boxes[:0], b)
}

func (t *tick) boxesIn(out []Box, b Box) []Box {
	t.around(b, func(x, y, z int, bl Block) bool {
		at := Vec3{float32(x), float32(y), float32(z)}
		for _, o := range t.dynamicBoxes(x, y, z, bl) {
			out = append(out, o.shift(at))
		}
		return true
	})
	return append(out, t.in.Solids...)
}

// reach gives the boxes a further move from where the player is now can meet.
func (t *tick) reach(d Vec3) []Box {
	b := t.end
	for a, v := range d {
		if v < 0 {
			b[a] += v
		} else {
			b[a+3] += v
		}
	}
	b[1]-- // fences are higher than their block
	return t.boxesIn(nil, b)
}

// near is how close two sides count as touching.
const near = 1e-6

// clip gives what a box leaves of a move. A box beside the player stops it. One the player is inside of
// pushes it out along the axis with the least to go, unless that is more than room allows.
func clip(b, o Box, m Vec3, room float32) Vec3 {
	var side, pen Vec3
	apart, axis := 0, 0
	var gap float32
	for a := range m {
		hi, lo := o[a+3]-b[a], b[a+3]-o[a] // how far in from the high and the low side
		if abs(hi) <= near {
			hi = 0
		}
		if abs(lo) <= near {
			lo = 0
		}
		switch {
		case lo <= 0:
			apart, axis, gap, side[a] = apart+1, a, lo, -1
		case hi <= 0:
			apart, axis, gap, side[a] = apart+1, a, hi, 1
		case hi > lo:
			pen[a], side[a] = lo, -1
		default:
			pen[a], side[a] = hi, 1
		}
	}
	switch apart {
	case 0:
		a := 2
		if k := map[bool]int{false: 0, true: 1}[pen[0] > pen[1]]; pen[k] <= pen[2] {
			a = k
		}
		if pen[a] > room {
			return m
		}
		if out := pen[a] * side[a]; out <= 0 {
			m[a] = min(m[a], out)
		} else {
			m[a] = max(m[a], out)
		}
	case 1:
		if gap-m[axis]*side[axis] > 0 {
			m[axis] = side[axis] * gap
		}
	}
	return m
}

// inside reports whether clip would call the player inside of the box.
func inside(b, o Box) bool {
	for a := range 3 {
		if o[a+3]-b[a] <= near || b[a+3]-o[a] <= near {
			return false
		}
	}
	return true
}

// run makes the moves one after the other against the boxes, the last box first.
func (t *tick) run(b Box, boxes []Box, moves ...Vec3) (Box, Vec3) {
	var sum Vec3
	for _, m := range moves {
		for i := len(boxes) - 1; i >= 0; i-- {
			if inside(b, boxes[i]) {
				t.stuck = true
			}
			m = clip(b, boxes[i], m, t.room)
		}
		b = b.shift(m)
		for a := range sum {
			sum[a] += m[a]
		}
	}
	return b, sum
}

func (t *tick) touches(b Box) bool {
	for _, o := range t.boxes {
		if b.overlaps(o) {
			return true
		}
	}
	return false
}

func (t *tick) collide() {
	want := t.move
	t.room = 1
	if t.s.Stuck >= 2 { // inside of blocks for two ticks: it walks out freely
		t.room = 0
	}
	t.stuck = false
	b, m := t.run(t.start, t.boxes, Vec3{0, want[1], 0}, Vec3{want[0], 0, 0}, Vec3{0, 0, want[2]})
	stuck := t.stuck
	t.s.Stepped = false
	down := want[1] < 0 && m[1] != want[1]
	if (m[0] != want[0] || m[2] != want[2]) && t.at.StepHeight > 0 && (t.s.Flying || t.s.OnGround || down) {
		if up, by, ok := t.stepUp(want); ok && by[0]*by[0]+by[2]*by[2] > m[0]*m[0]+m[2]*m[2] {
			b, m, t.s.Stepped = up, by, true
		}
	}
	if !stuck {
		t.s.Stuck = 0
	} else if t.s.Stuck < 2 {
		t.s.Stuck++
	}
	t.asked, t.move, t.end = want, m, b
}

// stepUp: up, along x and z, and down again by what was gained.
func (t *tick) stepUp(want Vec3) (Box, Vec3, bool) {
	var low []Box
	for _, o := range t.boxes {
		if o[1] < t.start[4] {
			low = append(low, o)
		}
	}
	b, m := t.run(t.start, low, Vec3{0, t.at.StepHeight, 0}, Vec3{want[0], 0, 0}, Vec3{0, 0, want[2]})
	b, d := t.run(b, low, Vec3{0, -m[1], 0})
	for a := range m {
		m[a] += d[a]
	}
	return b, m, !t.touches(b)
}

// sneakEdge shortens a sneaking player's move so that there is still something to step down to.
func (t *tick) sneakEdge() {
	if !t.s.OnGround || !t.in.Sneak {
		return
	}
	const in = 0.025
	low := t.start.shift(Vec3{0, -t.at.StepHeight * 1.01, 0})
	low[0], low[2], low[3], low[5] = low[0]+in, low[2]+in, low[3]-in, low[5]-in
	free := func(x, z float32) bool { return !t.touches(low.shift(Vec3{x, 0, z})) }
	nearer := func(v float32) float32 {
		if v < 0 {
			return min(v+0.05, 0)
		}
		return max(v-0.05, 0)
	}
	x, z := t.move[0], t.move[2]
	for x != 0 && free(x, 0) {
		x = nearer(x)
	}
	for z != 0 && free(0, z) {
		z = nearer(z)
	}
	for (x != 0 || z != 0) && free(x, z) {
		x, z = nearer(x), nearer(z)
	}
	if abs(x) <= tiny {
		t.s.Vel[0] = 0
	}
	if abs(z) <= tiny {
		t.s.Vel[2] = 0
	}
	t.move[0], t.move[2] = x, z
}

// Stands reports whether a sneaking player there has something under it to hold on to.
func Stands(s State, step float32, w World) bool {
	t := &tick{s: &s, in: &Input{}, w: w}
	const in = 0.025
	low := s.Box().shift(Vec3{0, -step * 1.01, 0})
	low[0], low[2], low[3], low[5] = low[0]+in, low[2]+in, low[3]-in, low[5]-in
	t.boxes = t.boxesIn(nil, low)
	return t.touches(low)
}

// finish takes the move and stops the velocity where it met something.
func (t *tick) finish() {
	s := t.s
	t.velIn = s.Vel
	cut := func(a int) bool { return abs(t.move[a]-t.asked[a]) > tiny }
	s.CollidedX, s.CollidedY, s.CollidedZ = cut(0), cut(1), cut(2)
	s.OnGround = s.CollidedY && t.asked[1] < 0 || !s.CollidedY && t.asked[1] == 0 && s.OnGround
	s.body = t.end
	s.Pos = t.end.feet()
	if s.CollidedX {
		s.Vel[0] = 0
	}
	if s.CollidedY {
		s.Vel[1] = 0
	}
	if s.CollidedZ {
		s.Vel[2] = 0
	}
	switch {
	case s.OnGround:
		s.FallDistance = 0
	case t.move[1] < 0:
		s.FallDistance -= t.move[1]
	}
}
