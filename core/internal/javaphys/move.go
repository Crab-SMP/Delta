package javaphys

import (
	"math"
	"sort"

	"delta/core/internal/bdsphys"
	"delta/core/internal/blocks"
)

func (t *tick) each(b Box, f func(x, y, z int, bl Block)) {
	for x := int(math.Floor(b[0])); x <= int(math.Floor(b[3])); x++ {
		for z := int(math.Floor(b[2])); z <= int(math.Floor(b[5])); z++ {
			for y := int(math.Floor(b[1])); y <= int(math.Floor(b[4])); y++ {
				f(x, y, z, t.w.JavaBlock(x, y, z))
			}
		}
	}
}

// boxes are the collision boxes a box runs into.
func (t *tick) boxes(b Box) (out []Box) {
	low := b
	low[1] -= 0.5 // fences
	t.each(low, func(x, y, z int, bl Block) {
		at := Vec3{float64(x), float64(y), float64(z)}
		for _, o := range t.shape(bl, y) {
			if o = o.move(at); b.hits(o) {
				out = append(out, o)
			}
		}
	})
	for _, o := range t.in.Solids {
		if b.hits(o) {
			out = append(out, o)
		}
	}
	return out
}

// shape gives the boxes of the blocks whose shape depends on the player too.
func (t *tick) shape(b Block, y int) []Box {
	feet := t.s.Pos[1]
	switch b.Kind {
	case bdsphys.KindScaffolding:
		if feet > float64(y)+1-1e-5 && !t.in.Shift {
			return []Box{{0, 0.875, 0, 1, 1, 1}}
		}
		return nil
	case bdsphys.KindPowderSnow:
		if t.s.Fall > 2.5 {
			return []Box{{0, 0, 0, 1, 0.9, 1}}
		}
		if t.at.Boots && feet > float64(y)+1-1e-5 && !t.in.Shift {
			return []Box{{0, 0, 0, 1, 1, 1}}
		}
		return nil
	}
	return b.Shape
}

func clip(boxes []Box, b Box, a int, d float64) float64 {
	c, e := (a+1)%3, (a+2)%3
	for _, o := range boxes {
		if math.Abs(d) < eps {
			return 0
		}
		if o[c] >= b[c+3]-eps || o[c+3] <= b[c]+eps || o[e] >= b[e+3]-eps || o[e+3] <= b[e]+eps {
			continue
		}
		if d > 0 && o[a] >= b[a+3]-eps {
			d = math.Min(d, o[a]-b[a+3])
		} else if d < 0 && o[a+3] <= b[a]+eps {
			d = math.Max(d, o[a+3]-b[a])
		}
	}
	return d
}

func collide(boxes []Box, b Box, v Vec3) (got Vec3) {
	order := [3]int{1, 0, 2}
	if math.Abs(v[0]) < math.Abs(v[2]) {
		order = [3]int{1, 2, 0}
	}
	for _, a := range order {
		if v[a] == 0 {
			continue
		}
		got[a] = clip(boxes, b, a, v[a])
		var by Vec3
		by[a] = got[a]
		b = b.move(by)
	}
	return got
}

// reach is a box widened by a move, a little more for what is only touched.
func reach(b Box, v Vec3) Box {
	for a, d := range v {
		if d < 0 {
			b[a] += d
		} else {
			b[a+3] += d
		}
	}
	return b.grow(1e-6)
}

func (t *tick) move() {
	s := t.s
	v := s.Vel
	if s.Stuck != (Vec3{}) {
		for a := range v {
			v[a] *= s.Stuck[a]
		}
		s.Vel, s.Stuck = Vec3{}, Vec3{}
	}
	b := s.box()
	if t.in.Shift && !s.Flying && v[1] <= 0 && (s.OnGround || s.Fall < t.at.StepHeight && !t.free(b, 0, 0, t.at.StepHeight-s.Fall)) {
		v = t.edge(b, v)
	}
	boxes := t.boxes(reach(b, v))
	got := collide(boxes, b, v)
	hit := func(a int) bool { return math.Abs(got[a]-v[a]) > 1e-7 }
	if (hit(0) || hit(2)) && (s.OnGround || v[1] < 0 && hit(1)) {
		got = t.step(b, v, got)
	}
	s.Pos = s.Pos.add(got)
	hx, hy, hz := hit(0), hit(1), hit(2)
	s.HorizontalHit = hx || hz
	s.OnGround = hy && v[1] < 0
	t.support(got)
	wanted := s.Vel
	if got[1] < 0 {
		s.Fall -= got[1]
	}
	if hx {
		s.Vel[0] = 0
	}
	if hz {
		s.Vel[2] = 0
	}
	if hy {
		s.Vel[1] = 0
		if s.OnGround && !t.in.Shift && -wanted[1] >= t.at.Gravity {
			k := 0.0
			switch t.below(0.2).Kind {
			case bdsphys.KindSlime:
				k = 1
			case bdsphys.KindBed:
				k = 0.75
			}
			// The part of the way that was left when it hit counts for the gravity and the drag of the tick.
			part := got[1] / wanted[1]
			s.Vel[1] = (part*t.at.Gravity - wanted[1]) * (1 - part*0.02) * k
		}
	}
	// Soul sand and honey slow a player near them, in the air too.
	in := t.block(s.Pos[0], s.Pos[1], s.Pos[2])
	if !s.Flying && !s.Gliding {
		slows := func(k bdsphys.Kind) bool { return k == bdsphys.KindSoulSand || k == bdsphys.KindHoney }
		if slows(in.Kind) || in.Liquid != bdsphys.LiquidWater && slows(t.under().Kind) {
			k := 0.4 + 0.6*t.at.MoveEfficiency
			s.Vel[0], s.Vel[2] = s.Vel[0]*k, s.Vel[2]*k
		}
	}
}

// step goes up what is in the way: the lowest height that gets farther.
func (t *tick) step(b Box, v, got Vec3) Vec3 {
	if got[1] < 0 {
		b, v = b.move(Vec3{0, got[1], 0}), Vec3{v[0], 0, v[2]}
	} else {
		v[1] = 0
	}
	base := math.Min(got[1], 0)
	boxes := t.boxes(reach(b, Vec3{v[0], t.at.StepHeight, v[2]}))
	var ups []float64
	for _, o := range boxes {
		for _, y := range []float64{o[1], o[4]} {
			if h := y - b[1]; h > 1e-7 && h <= t.at.StepHeight {
				ups = append(ups, h)
			}
		}
	}
	sort.Float64s(ups)
	for _, h := range ups {
		up := collide(boxes, b, Vec3{v[0], h, v[2]})
		if up[0]*up[0]+up[2]*up[2] > got[0]*got[0]+got[2]*got[2] {
			up[1] += base
			return up
		}
	}
	return got
}

// free: moved by x and z the player could fall by d.
func (t *tick) free(b Box, x, z, d float64) bool {
	o := b.move(Vec3{x, 0, z})
	o[4] = o[1]
	o[1] -= d + 1e-7
	return len(t.boxes(o)) == 0
}

// edge keeps a sneaking player on its block.
func (t *tick) edge(b Box, v Vec3) Vec3 {
	free := func(x, z float64) bool { return t.free(b, x, z, t.at.StepHeight) }
	less := func(d float64) float64 {
		if math.Abs(d) <= 0.05 {
			return 0
		}
		return d - math.Copysign(0.05, d)
	}
	for v[0] != 0 && free(v[0], 0) {
		v[0] = less(v[0])
	}
	for v[2] != 0 && free(0, v[2]) {
		v[2] = less(v[2])
	}
	for v[0] != 0 && v[2] != 0 && free(v[0], v[2]) {
		v[0], v[2] = less(v[0]), less(v[2])
	}
	return v
}

func (t *tick) surface(x, y, z int, b Block) float64 {
	if t.w.JavaBlock(x, y+1, z).Liquid == b.Liquid {
		return 1
	}
	if b.Depth >= 8 {
		return 8.0 / 9
	}
	return float64(8-b.Depth) / 9
}

func (t *tick) wet(b Box) (found bool) {
	t.each(b, func(x, y, z int, bl Block) { found = found || bl.Liquid != bdsphys.LiquidNone })
	return found
}

func (t *tick) eyesInWater() bool {
	p := t.s.Pos
	y := p[1] + t.s.Pose.eyes()
	b := t.block(p[0], y, p[2])
	return b.Liquid == bdsphys.LiquidWater && y < math.Floor(y)+t.surface(int(math.Floor(p[0])), int(math.Floor(y)), int(math.Floor(p[2])), b)
}

// liquid is how deep the player stands in one, and what its flow adds to the speed.
func (t *tick) liquid(kind bdsphys.Liquid, _ Vec3) (depth float64, push Vec3) {
	b := t.s.box().grow(-0.001)
	n := 0
	t.each(b, func(x, y, z int, bl Block) {
		if bl.Liquid != kind {
			return
		}
		top := float64(y) + t.surface(x, y, z, bl)
		if top < b[1] {
			return
		}
		depth = math.Max(depth, top-b[1])
		f := t.flow(x, y, z, bl)
		if depth < 0.4 {
			f = Vec3{f[0] * depth, f[1] * depth, f[2] * depth}
		}
		push, n = push.add(f), n+1
	})
	l := math.Sqrt(push[0]*push[0] + push[1]*push[1] + push[2]*push[2])
	if n == 0 || l*l < 1e-5 {
		return depth, Vec3{}
	}
	k := 0.014
	if kind == bdsphys.LiquidLava {
		k = 0.007 / 3
	}
	if k /= float64(n); l*k < 0.0045 && math.Abs(t.s.Vel[0]) < 0.003 && math.Abs(t.s.Vel[2]) < 0.003 {
		k = 0.0045 / l
	}
	for i := range push {
		push[i] *= k
	}
	return depth, push
}

func (t *tick) flow(x, y, z int, b Block) Vec3 {
	own := func(b Block) float64 {
		if b.Liquid == bdsphys.LiquidNone {
			return 0
		}
		if b.Depth >= 8 {
			return 8.0 / 9
		}
		return float64(8-b.Depth) / 9
	}
	var v Vec3
	for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		o := t.w.JavaBlock(x+d[0], y, z+d[1])
		if o.Liquid != bdsphys.LiquidNone && o.Liquid != b.Liquid {
			continue
		}
		h, k := own(o), 0.0
		if h == 0 {
			if !o.Solid {
				if low := t.w.JavaBlock(x+d[0], y-1, z+d[1]); low.Liquid == b.Liquid {
					k = own(b) - (own(low) - 8.0/9)
				}
			}
		} else {
			k = own(b) - h
		}
		v[0], v[2] = v[0]+float64(d[0])*k, v[2]+float64(d[1])*k
	}
	if b.Depth >= 8 {
		for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			if t.w.JavaBlock(x+d[0], y, z+d[1]).Solid || t.w.JavaBlock(x+d[0], y+1, z+d[1]).Solid {
				if l := math.Hypot(v[0], v[2]); l > 0 {
					v[0], v[2] = v[0]/l, v[2]/l
				}
				v[1] -= 6
				break
			}
		}
	}
	if l := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2]); l > 0 {
		return Vec3{v[0] / l, v[1] / l, v[2] / l}
	}
	return Vec3{}
}

// inside: what the blocks touched do to the next tick.
func (t *tick) inside() {
	s := t.s
	s.InSnow = false
	if s.OnGround && !t.in.Shift && math.Abs(s.Vel[1]) < 0.1 && t.below(0.2).Kind == bdsphys.KindSlime {
		k := 0.4 + math.Abs(s.Vel[1])*0.2
		s.Vel[0], s.Vel[2] = s.Vel[0]*k, s.Vel[2]*k
	}
	b := s.box().grow(-1e-5)
	t.each(b, func(x, y, z int, bl Block) {
		switch bl.Kind {
		case bdsphys.KindWeb:
			if !s.Flying {
				s.Stuck = Vec3{0.25, 0.05, 0.25}
			}
		case bdsphys.KindBerryBush:
			if !s.Flying {
				s.Stuck = Vec3{0.8, 0.75, 0.8}
			}
		case bdsphys.KindPowderSnow:
			s.InSnow = true
			if s.Flying {
				return
			}
			if at := t.block(s.Pos[0], s.Pos[1], s.Pos[2]); at.Kind == bdsphys.KindPowderSnow {
				s.Stuck = Vec3{0.9, 1.5, 0.9}
			}
		case bdsphys.KindHoney:
			dx, dz := math.Abs(float64(x)+0.5-s.Pos[0]), math.Abs(float64(z)+0.5-s.Pos[2])
			// The rule is about the speed before gravity and drag.
			was := s.Vel[1]/0.98 + 0.08
			if side := 0.4375 + half; !s.OnGround && s.Pos[1] <= float64(y)+0.9375-1e-7 && was < -0.08 && (dx+1e-7 > side || dz+1e-7 > side) {
				if was < -0.13 {
					s.Vel[0], s.Vel[2] = s.Vel[0]*-0.05/was, s.Vel[2]*-0.05/was
				}
				s.Vel[1], s.Fall = (-0.05-0.08)*0.98, 0
			}
		case bdsphys.KindBubbleUp, bdsphys.KindBubbleDown:
			if s.Flying {
				return
			}
			top := t.w.JavaBlock(x, y+1, z).Air
			switch down := bl.Kind == bdsphys.KindBubbleDown; {
			case down && top:
				s.Vel[1] = math.Max(-0.9, s.Vel[1]-0.03)
			case down:
				s.Vel[1] = math.Max(-0.3, s.Vel[1]-0.03)
			case top:
				s.Vel[1] = math.Min(1.8, s.Vel[1]+0.1)
			default:
				s.Vel[1] = math.Min(0.7, s.Vel[1]+0.06)
			}
		}
	})
}

// Clear is the step that takes a player at pos out of the blocks it is a little inside of, none if it is
// deeper in.
func Clear(pos Vec3, s *State, in *Input, at *Attributes, w World) Vec3 {
	const deep, hair = 0.3, 1e-6
	o := *s
	o.Pos = pos
	t := &tick{&o, in, at, w}
	for range 3 {
		b := o.box()
		hit := t.boxes(b)
		if len(hit) == 0 {
			break
		}
		best, axis := deep, -1
		for a := range 3 {
			for _, h := range hit {
				if up := h[a+3] - b[a]; up < math.Abs(best) {
					best, axis = up+hair, a
				}
				if down := b[a+3] - h[a]; down < math.Abs(best) {
					best, axis = -down-hair, a
				}
			}
		}
		if axis < 0 {
			return Vec3{}
		}
		o.Pos[axis] += best
	}
	return Vec3{o.Pos[0] - pos[0], o.Pos[1] - pos[1], o.Pos[2] - pos[2]}
}

// FromPalette gives what the client needs of a block of the palette. known is false when its boxes are not known.
func FromPalette(p *blocks.Palette, i uint32) (b Block, known bool) {
	b.Block, known = bdsphys.FromPalette(p, i)
	_, java, _ := p.Boxes(i)
	for _, o := range java {
		var f Box
		for k := range o {
			f[k] = float64(o[k])
		}
		b.Shape = append(b.Shape, f)
	}
	return b, known
}
