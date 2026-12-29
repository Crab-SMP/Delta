package bdsphys

import "testing"

func glideTick(s *State, in *Input, at *Attributes) {
	t := &tick{s: s, in: in, at: at, w: climbWorld{}, how: travelGlide}
	t.glide()
}

func glideNear(t *testing.T, what string, got, want Vec3) {
	t.Helper()
	for a := range got {
		if abs(got[a]-want[a]) > 1e-5 {
			t.Fatalf("%s: %v, want %v", what, got, want)
		}
	}
}

func TestGlideLevel(t *testing.T) {
	s, at := State{}, Default()
	glideTick(&s, &Input{}, &at)
	glideNear(t, "from rest", s.Vel, Vec3{0, -0.01764, 0.001782})
	if s.FallDistance != 1 {
		t.Fatalf("fall distance %v", s.FallDistance)
	}
	s, at.SlowFalling = State{}, 1
	glideTick(&s, &Input{}, &at)
	glideNear(t, "slow falling", s.Vel, Vec3{0, -0.002205, 0.00022275})
}

func TestGlideLookUp(t *testing.T) {
	s, at := State{Vel: Vec3{0, 0, 1}}, Default()
	glideTick(&s, &Input{Pitch: -30}, &at)
	if s.Vel[1] <= 0 || s.Vel[2] >= 1 {
		t.Fatalf("speed did not turn into height: %v", s.Vel)
	}
}

func TestGlideBoost(t *testing.T) {
	s, at := State{BoostTicks: 2}, Default()
	glideTick(&s, &Input{}, &at)
	glideNear(t, "first push", s.Vel, Vec3{0, -0.00882, 0.842391})
	if s.BoostTicks != 1 {
		t.Fatalf("ticks left %d", s.BoostTicks)
	}
	// It runs out off the elytra too, and pushes nobody there.
	k := &tick{s: &s, in: &Input{}, at: &at, w: climbWorld{}, how: travelAir}
	before := s.Vel
	k.glide()
	if s.BoostTicks != 0 || s.Vel != before {
		t.Fatalf("off the elytra: %d %v", s.BoostTicks, s.Vel)
	}
}

func TestGlideStep(t *testing.T) {
	at := Default()
	at.Elytra = true
	s := State{Pos: Vec3{0.5, 100, 0.5}, Width: 0.6, Height: 1.8}
	s = Step(s, &Input{Jump: true, Move: [2]float32{1, 1}}, &at, climbWorld{})
	// The keys do nothing and no other gravity is taken off.
	glideNear(t, "first tick", s.Vel, Vec3{0, -0.01764, 0.001782})
	glideNear(t, "first move", s.Pos, Vec3{0.5, 99.98236, 0.501782})
	if !s.Gliding || s.Height != 0.6 {
		t.Fatalf("start: %+v", s)
	}
	was := s
	s = Step(s, &Input{Move: [2]float32{1, 1}}, &at, climbWorld{})
	glideNear(t, "moved", s.Pos, Vec3{0.5, was.Pos[1] + s.Vel[1], 0.501782 + s.Vel[2]})
}

// What opens and folds an elytra on the server: presses of the jump key, and where the player is.
func TestWings(t *testing.T) {
	on := Default()
	on.Elytra = true
	creative := on
	creative.Creative = true
	air := State{Pos: Vec3{0.5, 100, 0.5}, Width: 0.6, Height: 1.8}
	with := func(f func(s *State)) State { s := air; f(&s); return s }
	open := func(ticks int) State {
		return with(func(s *State) { s.Gliding, s.GlideTicks = true, ticks })
	}
	for _, c := range []struct {
		name string
		s    State
		at   Attributes
		jump bool
		want bool
	}{
		{"press in the air", air, on, true, true},
		{"no press", air, on, false, false},
		{"key held since before", with(func(s *State) { s.WasJump = true }), on, true, false},
		{"press on the ground", with(func(s *State) { s.OnGround = true }), on, true, false},
		{"no elytra", air, Default(), true, false},
		{"flying", with(func(s *State) { s.Flying = true }), creative, true, false},
		{"glides on", open(50), on, false, true},
		{"early second press", open(10), on, true, true},
		{"second press", open(11), on, true, false},
		{"second press in creative mode", open(11), creative, true, true},
		{"landed", with(func(s *State) { s.Gliding, s.OnGround = true, true }), on, false, false},
		{"elytra off", open(5), Default(), false, false},
	} {
		s := c.s
		k := &tick{s: &s, in: &Input{Jump: c.jump}, at: &c.at, w: climbWorld{}}
		if k.wings(); s.Gliding != c.want {
			t.Errorf("%s: glides %v", c.name, s.Gliding)
		}
	}
}
