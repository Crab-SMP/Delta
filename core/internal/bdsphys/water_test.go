package bdsphys

import "testing"

// pool is water below y (sources) on a floor at -1, with stone where the test puts it.
type pool struct {
	below int
	set   map[[3]int]Block
}

func (p pool) Block(x, y, z int) Block {
	if b, ok := p.set[[3]int{x, y, z}]; ok {
		return b
	}
	switch {
	case y < 0:
		return Block{Boxes: []Box{{0, 0, 0, 1, 1, 1}}, Solid: true}
	case y < p.below:
		return Block{Liquid: LiquidWater}
	}
	return Block{Air: true}
}

func waterTick(s State, in Input, w World) *tick {
	at := Default()
	return &tick{s: &s, in: &in, at: &at, w: w}
}

func player(x, y, z float32) State {
	return State{Pos: Vec3{x, y, z}, Width: 0.6, Height: 1.8}
}

func close32(a, b float32) bool { return abs(a-b) < 1e-5 }

func TestWaterSensing(t *testing.T) {
	w := pool{below: 10}
	for _, c := range []struct {
		y    float32
		want bool
	}{{9.59, true}, {9.61, false}, {9, true}} {
		tk := waterTick(player(0.5, c.y, 0.5), Input{}, w)
		tk.senseWater()
		if tk.s.InWater != c.want {
			t.Errorf("feet at %v: in water %v", c.y, tk.s.InWater)
		}
	}
	// The head: eyes above the surface or below it.
	tk := waterTick(player(0.5, 8.3, 0.5), Input{}, w)
	tk.senseWater()
	if !tk.s.HeadInWater {
		t.Error("head at 9.92 is in the water")
	}
	tk = waterTick(player(0.5, 8.4, 0.5), Input{}, w)
	tk.senseWater()
	if tk.s.HeadInWater {
		t.Error("head at 10.02 is out of the water")
	}
}

func TestWaterSink(t *testing.T) {
	w := pool{below: 100}
	s := player(0.5, 50, 0.5)
	for range 100 {
		s = Step(s, &Input{}, &Attributes{Speed: 0.1, UnderwaterSpeed: 0.02, FrictionModifier: 1, AirDragModifier: 1}, w)
	}
	if !close32(s.Vel[1], -0.025) {
		t.Errorf("sinking at %v", s.Vel[1])
	}
}

func TestWaterJumpAndSneak(t *testing.T) {
	w := pool{below: 10}
	s := player(0.5, 5, 0.5)
	s.InWater, s.HeadInWater = true, true
	tk := waterTick(s, Input{Jump: true}, w)
	if !tk.swimUp() || !close32(tk.s.Vel[1], 0.04) {
		t.Errorf("jump in water: %v", tk.s.Vel[1])
	}
	tk = waterTick(s, Input{Sneak: true}, w)
	tk.sinkKey()
	if !close32(tk.s.Vel[1], -0.04) {
		t.Errorf("sneak in water: %v", tk.s.Vel[1])
	}
}

func TestWaterSwim(t *testing.T) {
	w := pool{below: 10}
	s := player(0.5, 5, 0.5)
	s.InWater, s.HeadInWater, s.Sprinting = true, true, true
	tk := waterTick(s, Input{Move: [2]float32{0, 1}}, w)
	tk.swimControl()
	if !tk.s.Swimming {
		t.Fatal("sprinting under water starts swimming")
	}
	tk.in.Pitch = 90 // looking down
	tk.s.Height = 0.6
	tk.swimControl()
	if !close32(tk.s.Vel[1], -0.085) {
		t.Errorf("swimming down: %v", tk.s.Vel[1])
	}
	tk.s.Sprinting = false
	tk.in.Move = [2]float32{}
	tk.swimControl()
	if tk.s.Swimming {
		t.Error("swimming goes on without sprint and input")
	}
}

func TestWaterDepthStrider(t *testing.T) {
	s := player(0.5, 0, 0.5)
	s.OnGround = true
	tk := waterTick(s, Input{}, pool{below: 10})
	tk.at.DepthStrider = 3
	tk.waterSpeed()
	if !close32(tk.speed, 0.1) {
		t.Errorf("speed %v", tk.speed)
	}
	tk.s.Vel = Vec3{1, 1, 1}
	tk.waterDrag()
	if !close32(tk.s.Vel[0], 0.546) || !close32(tk.s.Vel[1], 0.8) {
		t.Errorf("drag %v", tk.s.Vel)
	}
}

func TestWaterFlow(t *testing.T) {
	w := pool{below: 0, set: map[[3]int]Block{
		{0, 0, 0}: {Liquid: LiquidWater},
		{1, 0, 0}: {Liquid: LiquidWater, Depth: 1},
	}}
	tk := waterTick(player(0.5, 0, 0.5), Input{}, w)
	tk.senseWater()
	if !close32(tk.s.Vel[0], 0.014) || tk.s.Vel[2] != 0 {
		t.Errorf("push %v", tk.s.Vel)
	}
}

func TestWaterWaterlogged(t *testing.T) {
	// A waterlogged stair with its back to the west or north, and the one in front of an east stair.
	west := Block{Liquid: LiquidWater, Depth: 1, Solid: true, Stair: true, Closed: 2}
	north := Block{Liquid: LiquidWater, Depth: 1, Solid: true, Stair: true, Closed: 4}
	slab := Block{Liquid: LiquidWater, Depth: 1, Solid: true}
	east := Block{Liquid: LiquidWater, Solid: true, Stair: true, Closed: 1}
	water, low := Block{Liquid: LiquidWater}, Block{Liquid: LiquidWater, Depth: 1}
	for _, c := range []struct {
		name string
		set  map[[3]int]Block
		x, z float32
	}{
		{"slab", map[[3]int]Block{{0, 0, 0}: water, {1, 0, 0}: slab}, 0.014, 0},
		{"back towards the water", map[[3]int]Block{{0, 0, 0}: water, {1, 0, 0}: west}, 0, 0},
		{"side towards the water", map[[3]int]Block{{0, 0, 0}: water, {1, 0, 0}: north}, 0.014, 0},
		{"inside a stair, open side", map[[3]int]Block{{0, 0, 0}: east, {0, 0, -1}: low}, 0, -0.014},
		{"inside a stair, back", map[[3]int]Block{{0, 0, 0}: east, {1, 0, 0}: low}, 0, 0},
		{"inner corner", map[[3]int]Block{{0, 0, 0}: east, {0, 0, -1}: low, {-1, 0, 0}: {Stair: true, Closed: 4, Solid: true}}, 0, 0},
	} {
		tk := waterTick(player(0.5, 0, 0.5), Input{}, pool{below: 0, set: c.set})
		tk.senseWater()
		if !close32(tk.s.Vel[0], c.x) || !close32(tk.s.Vel[2], c.z) {
			t.Errorf("%s: push %v", c.name, tk.s.Vel)
		}
	}
}

func TestWaterClimbOut(t *testing.T) {
	stone := Block{Boxes: []Box{{0, 0, 0, 1, 1, 1}}, Solid: true}
	w := pool{below: 10, set: map[[3]int]Block{{1, 9, 0}: stone}}
	s := player(0.7, 9.5, 0.5)
	s.CollidedX = true
	tk := waterTick(s, Input{}, w)
	tk.how, tk.yBefore = travelWater, 9.5
	tk.climbOut()
	if tk.s.Vel[1] != 0.3 {
		t.Errorf("at the edge: %v", tk.s.Vel[1])
	}
	tk = waterTick(player(0.7, 8, 0.5), Input{}, w)
	tk.s.CollidedX = true
	tk.how, tk.yBefore = travelWater, 8
	tk.climbOut()
	if tk.s.Vel[1] != 0 {
		t.Errorf("under water: %v", tk.s.Vel[1])
	}
}

// Under water, moving forward keeps a player swimming after the sprint ends; at the surface looking up ends it.
func TestWaterSwimGoesOn(t *testing.T) {
	w := pool{below: 10}
	for _, c := range []struct {
		name     string
		y, pitch float32
		want     bool
	}{{"under water", 5, 0, true}, {"under water looking up", 5, -60, true},
		{"at the surface", 9.7, 0, true}, {"at the surface looking up", 9.7, -60, false}} {
		s := player(0.5, c.y, 0.5)
		s.Height, s.InWater, s.Swimming = 0.6, true, true
		tk := waterTick(s, Input{Move: [2]float32{0, 1}, Pitch: c.pitch}, w)
		tk.swimTrigger()
		if tk.s.Swimming != c.want {
			t.Errorf("%s: swimming %v", c.name, tk.s.Swimming)
		}
	}
}

// A waterlogged block holds no head under water and does not keep a player from climbing out.
func TestWaterLoggedBlockIsNoLiquid(t *testing.T) {
	slab := Block{Liquid: LiquidWater, Solid: true, Boxes: []Box{{0, 0, 0, 1, 0.5, 1}}}
	w := pool{below: 10, set: map[[3]int]Block{{0, 9, 0}: slab}}
	tk := waterTick(player(0.5, 8.3, 0.5), Input{}, w)
	tk.senseWater()
	if !tk.s.InWater || tk.s.HeadInWater {
		t.Errorf("in water %v, head in water %v", tk.s.InWater, tk.s.HeadInWater)
	}
	box := Box{0.2, 9.6, 0.2, 0.8, 11.4, 0.8}
	if tk.wetOrBlocked(box) {
		t.Error("above the slab nothing is in the way")
	}
}

// Sneaking does not slow the wish to move in water.
func TestWaterSneakKeepsPace(t *testing.T) {
	w := pool{below: 10}
	run := func(sneak bool) float32 {
		s := player(0.5, 2, 0.5)
		s.InWater, s.Sneaking = true, sneak
		at := Default()
		return Step(s, &Input{Move: [2]float32{0, 1}}, &at, w).Pos[2] - 0.5
	}
	if a, b := run(true), run(false); a != b || a <= 0 {
		t.Errorf("sneaking %v, not sneaking %v", a, b)
	}
}

// The input after a teleport is not travelled, but its keys count: sinking and the push of the jump key are there after it.
func TestWaterTeleportKeys(t *testing.T) {
	w := pool{below: 10}
	at, to := Default(), Vec3{0.5, 5, 0.5}
	for _, c := range []struct {
		in   Input
		want float32
	}{{Input{}, 0}, {Input{Jump: true}, 0.04}, {Input{Sneak: true}, -0.04}} {
		c.in.Teleport = &to
		s := Step(player(0.5, 60, 0.5), &c.in, &at, w)
		if s.Pos != to || !close32(s.Vel[1], c.want) {
			t.Errorf("jump %v sneak %v: at %v, speed %v", c.in.Jump, c.in.Sneak, s.Pos, s.Vel)
		}
	}
}
