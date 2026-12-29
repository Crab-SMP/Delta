package bdsphys

import "testing"

type climbWorld map[[3]int]Block

func (w climbWorld) Block(x, y, z int) Block {
	if b, ok := w[[3]int{x, y, z}]; ok {
		return b
	}
	return Block{Air: true}
}

var climbStone = Block{Solid: true, Boxes: []Box{{0, 0, 0, 1, 1, 1}}}

func climbNear(a, b float32) bool { return abs(a-b) < 1e-4 }

func climbRun(t *testing.T, s State, in Input, at Attributes, w World, ticks int, check func(i int, was, now State)) State {
	t.Helper()
	for i := range ticks {
		tick := in
		n := Step(s, &tick, &at, w)
		if check != nil {
			check(i, s, n)
		}
		s = n
	}
	return s
}

// A ladder in front of a wall: the block at x 0, z 0, the wall behind it at z 1.
func climbLadder() climbWorld {
	w := climbWorld{[3]int{0, 0, 0}: climbStone}
	for y := 1; y < 12; y++ {
		w[[3]int{0, y, 0}] = Block{Kind: KindLadder}
		w[[3]int{0, y, 1}] = climbStone
	}
	return w
}

func climbPlayer(x, y, z float32) State {
	return State{Pos: Vec3{x, y, z}, Width: 0.6, Height: 1.8}
}

func TestClimbLadderUpDownHold(t *testing.T) {
	w, at := climbLadder(), Default()
	s := climbRun(t, climbPlayer(0.5, 1, 0.69), Input{Move: [2]float32{0, 1}}, at, w, 10, nil)
	s = climbRun(t, s, Input{Move: [2]float32{0, 1}}, at, w, 5, func(i int, was, now State) {
		if !climbNear(now.Pos[1]-was.Pos[1], 0.2) {
			t.Fatalf("up, tick %d: moved %v", i, now.Pos[1]-was.Pos[1])
		}
	})
	held := climbRun(t, s, Input{Sneak: true}, at, w, 6, nil) // the climb runs out
	held = climbRun(t, held, Input{Sneak: true}, at, w, 5, func(i int, was, now State) {
		if !climbNear(now.Pos[1], was.Pos[1]) {
			t.Fatalf("held, tick %d: moved %v", i, now.Pos[1]-was.Pos[1])
		}
	})
	climbRun(t, held, Input{}, at, w, 8, func(i int, was, now State) {
		if d := now.Pos[1] - was.Pos[1]; i > 2 && now.Pos[1] > 1.3 && !climbNear(d, -0.2) {
			t.Fatalf("down, tick %d: moved %v", i, d)
		}
		if now.FallDistance > 0.21 {
			t.Fatalf("down, tick %d: fall distance %v", i, now.FallDistance)
		}
	})
}

func TestClimbJumpOnLadder(t *testing.T) {
	s := climbPlayer(0.5, 3, 0.5)
	in, at := Input{Jump: true}, Default()
	k := &tick{s: &s, in: &in, at: &at, w: climbLadder()}
	if !k.climbJump() || s.Vel[1] != 0.2 || s.JumpDelay != 0 {
		t.Fatalf("ladder: vy %v delay %d", s.Vel[1], s.JumpDelay)
	}
	s.InScaffolding = true
	if !k.climbJump() || s.Vel[1] != 0.15 || s.JumpDelay != 10 {
		t.Fatalf("scaffolding: vy %v delay %d", s.Vel[1], s.JumpDelay)
	}
	s.InScaffolding, s.Pos[0] = false, 5.5
	if k.climbJump() {
		t.Fatal("jumped by climbing in the open")
	}
}

func climbTower() climbWorld {
	w := climbWorld{[3]int{0, 0, 0}: climbStone}
	for y := 1; y < 5; y++ {
		w[[3]int{0, y, 0}] = Block{Kind: KindScaffolding}
	}
	return w
}

func TestClimbScaffoldingTopAndSink(t *testing.T) {
	w, at := climbTower(), Default()
	s := climbRun(t, climbPlayer(0.5, 6.3, 0.5), Input{}, at, w, 30, nil)
	if !s.OnGround || !climbNear(s.Pos[1], 5) || !s.OnScaffolding || !s.CanDescend || s.InScaffolding {
		t.Fatalf("on top: %+v", s)
	}
	s = climbRun(t, s, Input{Sneak: true}, at, w, 8, func(i int, was, now State) {
		if d := now.Pos[1] - was.Pos[1]; !climbNear(d, -0.15) || now.FallDistance > 0.16 {
			t.Fatalf("sinking, tick %d: moved %v, fall %v", i, d, now.FallDistance)
		}
	})
	s = climbRun(t, s, Input{}, at, w, 20, nil)
	if !s.OnGround || !climbNear(s.Pos[1], 3) || !s.InScaffolding {
		t.Fatalf("after letting go: %v %v", s.Pos, s.OnGround)
	}
}

func TestClimbScaffoldingHanging(t *testing.T) {
	w := climbWorld{[3]int{0, 3, 0}: {Kind: KindScaffolding}}
	s := climbPlayer(0.5, 4, 0.5)
	s.FallDistance = 3
	at := Default()
	k := &tick{s: &s, in: &Input{}, at: &at, w: w}
	k.climbFlags()
	if !s.OnScaffolding || s.CanDescend || s.FallDistance != 0 {
		t.Fatalf("over hanging scaffolding: %+v", s)
	}
}

func TestClimbPowderSnow(t *testing.T) {
	snow := Block{Kind: KindPowderSnow}
	at := Default()
	s := climbPlayer(0.5, 2, 0.5)
	k := &tick{s: &s, in: &Input{}, at: &at, w: climbWorld{}, start: s.Box()}
	if k.climbBoxes(0, 1, 0, snow) != nil {
		t.Fatal("floor without boots")
	}
	s.FallDistance = 3
	if b := k.climbBoxes(0, 1, 0, snow); len(b) != 1 || b[0][4] != 0.9 {
		t.Fatalf("long fall: %v", b)
	}
	s.FallDistance, at.LeatherBoots = 0, true
	if b := k.climbBoxes(0, 1, 0, snow); len(b) != 1 || b[0][4] != 1 {
		t.Fatalf("boots: %v", b)
	}
	if k.climbBoxes(0, 2, 0, snow) != nil {
		t.Fatal("floor from inside")
	}
}
