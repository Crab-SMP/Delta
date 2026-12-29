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
	s := State{Pos: Vec3{0.5, 100, 0.5}, Width: 0.6, Height: 1.8}
	s = Step(s, &Input{StartGlide: true, Move: [2]float32{1, 1}}, &at, climbWorld{})
	// The keys do nothing and no other gravity is taken off.
	glideNear(t, "first tick", s.Vel, Vec3{0, -0.01764, 0.001782})
	if !s.Gliding || s.Height != 0.6 || s.Pos != (Vec3{0.5, 100, 0.5}) {
		t.Fatalf("start: %+v", s)
	}
	was := s
	s = Step(s, &Input{Move: [2]float32{1, 1}}, &at, climbWorld{})
	glideNear(t, "moved", s.Pos, Vec3{0.5, was.Pos[1] + was.Vel[1], 0.5 + was.Vel[2]})
}
