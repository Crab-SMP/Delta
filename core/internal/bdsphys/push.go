package bdsphys

// What moves a player from outside: pistons. Entities do not: a vanilla server's player has nothing that
// lets another entity push him.

const (
	// pistonCarry is how far a block moving sideways takes along what stands on it, each step.
	pistonCarry = 0.5
	// carrySlab is how high above the block's top something still stands on it.
	carrySlab = 0.05
	// shoveRest is what is left to walk of a shove too long to walk whole.
	shoveRest = 0.4
)

// Piston is one step of something a piston moves: a block on its way or the head. A step is half a block,
// so a whole extension or retraction is two of them.
type Piston struct {
	// From and To are the box before and after the step, in the world. For the head both are its box
	// after the step.
	From, To Box
	// Dir is one block along the motion, on one axis: the way the piston faces, turned round for a block
	// on its way back.
	Dir   Vec3
	Head  bool
	Slime bool // a slime block: it throws
}

// pistons moves the player with and out of the way of what pistons moved since the last tick. The list is
// in the game's order: of each piston its blocks, the farthest along the motion first, then its head.
func (t *tick) pistons(list []Piston) {
	for _, p := range list {
		t.piston(p)
	}
}

func (t *tick) piston(p Piston) {
	s := t.s
	b := s.Box()
	// Any block moving sideways carries what stands on it, not honey alone.
	if !p.Head && p.Dir[1] == 0 {
		f := p.From
		top := Box{f[0], f[4], f[2], f[3], f[4] + carrySlab, f[5]}
		if b.overlaps(top) && b[1] >= top[1] &&
			s.Pos[0] >= top[0] && s.Pos[0] <= top[3] && s.Pos[2] >= top[2] && s.Pos[2] <= top[5] {
			t.shove(Vec3{p.Dir[0] * pistonCarry, 0, p.Dir[2] * pistonCarry})
			return
		}
	}
	u := p.From
	for a := range 3 {
		u[a], u[a+3] = min(u[a], p.To[a]), max(u[a+3], p.To[a+3])
	}
	if !b.overlaps(u) {
		return
	}
	// Out to the far side of all the space the step swept.
	var v Vec3
	for a, d := range p.Dir {
		switch {
		case d > 0:
			v[a] = u[a+3] - b[a]
		case d < 0:
			v[a] = u[a] - b[a+3]
		}
	}
	if p.Slime && !p.Head {
		// The whole velocity becomes one block a tick along the push.
		s.Vel = Vec3{}
		for a := range v {
			if abs(v[a]) >= 1e-4 {
				s.Vel[a] = v[a] / abs(v[a])
			}
		}
	}
	t.shove(v)
}

// shove moves the player by v at once, stopped by blocks. The velocity stays.
func (t *tick) shove(v Vec3) {
	s := t.s
	b := s.Box()
	if l := sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2]); l >= max(s.Width, s.Height)*0.5+0.5 {
		var jump Vec3
		for a := range v {
			jump[a] = v[a] * (l - shoveRest) / l
			v[a] -= jump[a]
		}
		b = b.shift(jump)
	}
	reach := b
	for a, d := range v {
		if d < 0 {
			reach[a] += d
		} else {
			reach[a+3] += d
		}
	}
	reach[1]-- // fences are higher than their block
	boxes := t.boxesIn(nil, reach)
	room, stuck := t.room, t.stuck
	t.room = 0
	b, _ = t.run(b, boxes, Vec3{0, v[1], 0}, Vec3{v[0], 0, 0}, Vec3{0, 0, v[2]})
	t.room, t.stuck = room, stuck
	s.body, s.Pos = b, b.feet()
}
