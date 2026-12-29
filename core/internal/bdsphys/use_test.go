package bdsphys

import "testing"

func useNear(a, b float32) bool { return abs(a-b) < 1e-5 }

func TestUseSlow(t *testing.T) {
	for _, c := range []struct{ modifier, want float32 }{
		{0, 1}, {1, 1}, {UseDefault, 0.1225}, {0.5, 0.25},
	} {
		k := tick{s: &State{}, local: Vec3{1, 0, -0.3}}
		k.useSlow(c.modifier)
		if !useNear(k.local[0], c.want) || !useNear(k.local[2], -0.3*c.want) {
			t.Errorf("modifier %v: %v, want factor %v", c.modifier, k.local, c.want)
		}
	}
}

func TestUseRiptideImpulse(t *testing.T) {
	for level, want := range map[uint8]float32{1: 1.5, 2: 2.25, 3: 3} {
		if v := riptideImpulse(level, 0, 0); !useNear(v[0], 0) || !useNear(v[1], 0) || !useNear(v[2], want) {
			t.Errorf("level %d south: %v", level, v)
		}
		if v := riptideImpulse(level, 90, 0); !useNear(v[0], -want) || !useNear(v[2], 0) {
			t.Errorf("level %d west: %v", level, v)
		}
		if v := riptideImpulse(level, 0, -90); !useNear(v[1], want) || !useNear(v[2], 0) {
			t.Errorf("level %d up: %v", level, v)
		}
	}
}

func useRiptide(s *State, level uint8, spin *int) {
	k := tick{s: s, in: &Input{}}
	k.riptide(level, spin)
}

func TestUseRiptideStart(t *testing.T) {
	for _, c := range []struct {
		name string
		s    State
		y    float32
	}{
		{"in the air", State{}, 0},
		{"on ground", State{OnGround: true}, 0.08},
		{"wading", State{OnGround: true, InWater: true, Vel: Vec3{0, -0.005, 0}}, -0.005},
		{"under water", State{OnGround: true, InWater: true, HeadInWater: true}, 0.08},
	} {
		s, spin := c.s, 0
		useRiptide(&s, 1, &spin)
		if !useNear(s.Vel[1], c.y) || !useNear(s.Vel[2], 1.5) || spin != 1 {
			t.Errorf("%s: vel %v spin %d", c.name, s.Vel, spin)
		}
	}
}

func TestUseSpinEnd(t *testing.T) {
	// In the air it lasts 19 ticks, the 20th ends it.
	s, spin, n := State{}, 0, 0
	for useRiptide(&s, 3, &spin); spin > 0; useRiptide(&s, 0, &spin) {
		n++
	}
	if n != 19 {
		t.Errorf("in the air: %d ticks", n)
	}
	// On the ground it ends in the sixth.
	s, spin, n = State{OnGround: true}, 0, 0
	for useRiptide(&s, 3, &spin); spin > 0; useRiptide(&s, 0, &spin) {
		n++
	}
	if n != 5 {
		t.Errorf("on ground: %d ticks", n)
	}
	// A wall ends it at once.
	s, spin = State{CollidedZ: true}, 4
	useRiptide(&s, 0, &spin)
	if spin != 0 {
		t.Errorf("at a wall: spin %d", spin)
	}
}

func TestUseRespawn(t *testing.T) {
	s := Respawned(State{Vel: Vec3{1, 2, 3}, FallDistance: 9, OnGround: true, Gliding: true, Credit: 0.2},
		Vec3{4, 5, 6})
	if s.Pos != (Vec3{4, 5, 6}) || s.Vel != (Vec3{}) || s.FallDistance != 0 || s.Gliding || !s.OnGround || s.Credit != 0.2 {
		t.Errorf("%+v", s)
	}
}
