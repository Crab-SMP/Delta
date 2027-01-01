package bdsphys

import "testing"

// forcesFloor is stone below y 100 and air above.
type forcesFloor struct{}

func (forcesFloor) Block(_, y, _ int) Block {
	if y < 100 {
		return Block{Solid: true, Boxes: []Box{{0, 0, 0, 1, 1, 1}}}
	}
	return Block{Air: true}
}

func forcesStanding() State {
	return State{Pos: Vec3{0.5, 100, 0.5}, Vel: Vec3{0, -0.0784, 0}, Width: 0.6, Height: 1.8, OnGround: true}
}

func forcesRun(s State, at Attributes, in ...Input) State {
	for i := range in {
		s = Step(s, &in[i], &at, forcesFloor{})
	}
	return s
}

func forcesNear(t *testing.T, what string, got, want float32) {
	t.Helper()
	if abs(got-want) > 1e-3 {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

// A standing player that is knocked back; a server's places agree, but for its pull towards the client.
func TestForcesKnockback(t *testing.T) {
	motion := Vec3{0, 0.4, -0.4}
	s := forcesRun(forcesStanding(), Default(), Input{Motion: &motion})
	forcesNear(t, "y after one tick", s.Pos[1], 100.4)
	forcesNear(t, "z after one tick", s.Pos[2], 0.5-0.4)
	s = forcesRun(s, Default(), Input{}, Input{})
	forcesNear(t, "y after three ticks", s.Pos[1], 100+0.4+0.3136+0.2289)
	// The ground friction still counts in the tick of the knockback.
	forcesNear(t, "z after three ticks", s.Pos[2], 0.5-0.4-0.2184-0.1987)
}

// A sprinting player is teleported: the next tick the server runs starts from no speed.
func TestForcesTeleport(t *testing.T) {
	s := forcesStanding()
	s.Vel, s.Sprinting = Vec3{0, -0.0784, 0.1532}, true
	to := Vec3{5.5, 100, 9.5}
	s = forcesRun(s, Default(), Input{Teleport: &to, Move: [2]float32{0, 1}})
	forcesNear(t, "x", s.Pos[0], 5.5)
	forcesNear(t, "z, the input is lost", s.Pos[2], 9.5)
	s = forcesRun(s, Default(), Input{Move: [2]float32{0, 1}})
	forcesNear(t, "z a tick later", s.Pos[2], 9.5+0.1274)
}

func TestForcesSneakLate(t *testing.T) {
	ahead := Input{Move: [2]float32{0, 1}}
	start, stop := ahead, ahead
	start.StartSneak, stop.StopSneak = true, true
	at := Default()
	walk := forcesRun(forcesStanding(), at, ahead).Pos[2]
	if got := forcesRun(forcesStanding(), at, start); got.Pos[2] != walk || got.Height != 1.49 {
		t.Errorf("first tick of sneaking: z %v height %v", got.Pos[2], got.Height)
	}
	s := forcesStanding()
	s.Sneaking = true
	forcesNear(t, "sneaking", forcesRun(s, at, ahead).Pos[2]-0.5, (walk-0.5)*0.3)
	forcesNear(t, "tick that stops", forcesRun(s, at, stop).Pos[2]-0.5, (walk-0.5)*0.3)
	at.SwiftSneak = 3
	forcesNear(t, "swift sneak III, too early", forcesRun(s, at, ahead).Pos[2]-0.5, (walk-0.5)*0.3)
	s.SwiftReady = true
	forcesNear(t, "swift sneak III", forcesRun(s, at, ahead).Pos[2]-0.5, (walk-0.5)*0.75)
}

// Rising and sinking in creative flight, as seen on a server.
func TestForcesFlyKeys(t *testing.T) {
	s := State{Pos: Vec3{0.5, 110, 0.5}, Width: 0.6, Height: 1.8, Flying: true}
	up := Input{Ascend: true}
	s = forcesRun(s, Default(), up, up)
	forcesNear(t, "up two ticks", s.Pos[1], 110+0.15+0.24)
	s = forcesRun(s, Default(), Input{})
	forcesNear(t, "no key", s.Pos[1], 110+0.15+0.24+0.144)
	s = State{Pos: Vec3{0.5, 110, 0.5}, Width: 0.6, Height: 1.8, Flying: true}
	forcesNear(t, "down", forcesRun(s, Default(), Input{DescendSlow: true}).Pos[1], 110-0.15)
}

func TestForcesFlySprint(t *testing.T) {
	s := State{Pos: Vec3{0.5, 110, 0.5}, Width: 0.6, Height: 1.8, Flying: true}
	ahead := Input{Move: [2]float32{0, 1}}
	slow := forcesRun(s, Default(), ahead).Pos[2] - 0.5
	ahead.StartSprint = true
	forcesNear(t, "sprinting", forcesRun(s, Default(), ahead).Pos[2]-0.5, slow*2)
}

func TestForcesLevitate(t *testing.T) {
	at := Default()
	at.Levitation = 2
	s := forcesStanding()
	s.Vel = Vec3{}
	s = forcesRun(s, at, Input{})
	forcesNear(t, "velocity", s.Vel[1], 0.02*0.98)
}

func TestForcesJumpSpeed(t *testing.T) {
	at := Default()
	at.JumpBoost = 2
	s := forcesRun(forcesStanding(), at, Input{Jump: true})
	forcesNear(t, "jump boost II", s.Pos[1], 100.62)
}

// Without the move keys a flyer's sideways speed drops to 0.75 of what the air leaves.
func TestForcesFlyStop(t *testing.T) {
	s := State{Pos: Vec3{0.5, 110, 0.5}, Vel: Vec3{0, 0, 0.4}, Width: 0.6, Height: 1.8, Flying: true}
	forcesNear(t, "no keys", forcesRun(s, Default(), Input{}).Vel[2], 0.4*0.91*0.75)
	at := Default()
	at.Creative = true
	s.Vel[1] = 0.1
	stop := forcesRun(s, at, Input{})
	forcesNear(t, "creative, no keys", stop.Vel[2], 0.4*0.91*0.375)
	forcesNear(t, "creative, up", stop.Pos[1]-110, 0.0375)
	s.Vel[1] = 0
	// The smallest wish a client sends to say it stands, 0.01, still counts as one.
	got := forcesRun(s, Default(), Input{Move: [2]float32{0.01, 0}}).Vel[2]
	forcesNear(t, "a wish of 0.01", got, 0.4*0.91)
}

func TestForcesLongMove(t *testing.T) {
	s := forcesStanding()
	s.Vel, s.OnGround = Vec3{30, 0, 40}, false
	got := forcesRun(s, Default(), Input{})
	forcesNear(t, "x", got.Pos[0]-s.Pos[0], 9.6)
	forcesNear(t, "z", got.Pos[2]-s.Pos[2], 12.8)
}

// A firework's time runs on in the input after a teleport.
func TestForcesTeleportBoost(t *testing.T) {
	at := Default()
	to := Vec3{0.5, 100, 0.5}
	s := Step(State{BoostTicks: 5, Width: 0.6, Height: 1.8}, &Input{Teleport: &to}, &at, climbWorld{})
	if s.BoostTicks != 4 {
		t.Fatalf("ticks left %d", s.BoostTicks)
	}
}

func TestForcesSprintEnds(t *testing.T) {
	const d = 0.70710677
	for _, c := range []struct {
		name string
		in   Input
		want bool
	}{
		{"ahead", Input{Move: [2]float32{0, 1}}, true},
		{"ahead and aside", Input{Move: [2]float32{d, d}}, true},
		{"aside", Input{Move: [2]float32{1, 0}}, false},
		{"back", Input{Move: [2]float32{0, -1}}, false},
		{"nothing", Input{}, false},
		{"sneaking", Input{Move: [2]float32{0, 1}, Sneak: true}, false},
	} {
		s := State{Sprinting: true}
		k := tick{s: &s, in: &c.in, at: &Attributes{}}
		k.wish()
		if s.Sprinting != c.want {
			t.Errorf("%s: sprinting %v", c.name, s.Sprinting)
		}
	}
}

// An item that slows blocks a sprint's start; one that slows enough ends it; one with modifier 1 does neither.
func TestForcesUseSprint(t *testing.T) {
	for _, c := range []struct {
		modifier  float32
		was, want bool
	}{
		{0, false, true}, {0, true, true},
		{1, false, true}, {1, true, true},
		{UseDefault, false, false}, {UseDefault, true, false},
		{0.9, false, false}, {0.9, true, true},
	} {
		s := State{Sprinting: c.was}
		k := tick{s: &s, in: &Input{Move: [2]float32{0, 1}, SprintDown: true, UseModifier: c.modifier}, at: &Attributes{}, w: climbWorld{}}
		k.toggles()
		if s.Sprinting != c.want {
			t.Errorf("modifier %v, sprinting before %v: %v", c.modifier, c.was, s.Sprinting)
		}
	}
}
