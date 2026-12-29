package javaphys

import (
	"math"
	"testing"

	"delta/core/internal/bdsphys"
)

// flat is a floor up to y 0 of one block, with others put into it.
type flat struct {
	floor Block
	at    map[[3]int]Block
}

func (w *flat) JavaBlock(x, y, z int) Block {
	if b, ok := w.at[[3]int{x, y, z}]; ok {
		return b
	}
	if y < 0 {
		return w.floor
	}
	return Block{Block: bdsphys.Block{Air: true}}
}

func full(kind bdsphys.Kind, friction float32) Block {
	return Block{Block: bdsphys.Block{Kind: kind, Friction: friction, Solid: true}, Shape: []Box{{0, 0, 0, 1, 1, 1}}}
}

func inside(kind bdsphys.Kind) Block { return Block{Block: bdsphys.Block{Kind: kind}} }

func water() Block { return Block{Block: bdsphys.Block{Liquid: bdsphys.LiquidWater}} }

func low(h float64) Block {
	b := full(0, 0.6)
	b.Shape = []Box{{0, 0, 0, 1, h, 1}}
	return b
}

// fill puts a block into a range of places, the ends included.
func (w *flat) fill(b Block, x0, y0, z0, x1, y1, z1 int) *flat {
	if w.at == nil {
		w.at = map[[3]int]Block{}
	}
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			for z := z0; z <= z1; z++ {
				w.at[[3]int{x, y, z}] = b
			}
		}
	}
	return w
}

func stone() *flat { return &flat{floor: full(0, 0.6)} }

func standing(x, y, z float64) State {
	return State{Pos: Vec3{x, y, z}, Vel: Vec3{0, -0.0784, 0}, OnGround: true}
}

func near(t *testing.T, what string, got, want, by float64) {
	t.Helper()
	if math.Abs(got-want) > by {
		t.Errorf("%s = %.5f, want %.5f", what, got, want)
	}
}

func run(s State, in Input, at Attributes, w World, n int) State {
	for range n {
		s = Step(s, &in, &at, w)
	}
	return s
}

var ahead = [2]float64{0, 1}

// The steady speeds of the game, blocks a second.
func TestSpeeds(t *testing.T) {
	ice := &flat{floor: full(0, 0.98)}
	for _, c := range []struct {
		what string
		in   Input
		w    *flat
		at   func(*Attributes)
		want float64
	}{
		{"walk", Input{Move: ahead}, stone(), nil, 4.317},
		{"sprint", Input{Move: ahead, Sprint: true}, stone(), nil, 5.612},
		{"sneak", Input{Move: ahead, Shift: true}, stone(), nil, 1.295},
		{"diagonal sneak", Input{Move: [2]float64{1, 1}, Shift: true}, stone(), nil, 1.295 * math.Sqrt2},
		{"diagonal", Input{Move: [2]float64{1, 1}}, stone(), nil, 4.405}, // the keys' 0.98 is stretched to 1
		{"using an item", Input{Move: ahead, Using: true}, stone(), nil, 0.863},
		{"soul sand", Input{Move: ahead}, &flat{floor: full(bdsphys.KindSoulSand, 0.6)}, nil, 2.508},
		{"ice, sprint", Input{Move: ahead, Sprint: true}, ice, nil, 5.404},
		{"flying", Input{Move: ahead}, stone(), func(a *Attributes) { a.Creative = true }, 10.89},
	} {
		at := Default()
		s := standing(0.5, 0, 0.5)
		if c.at != nil {
			c.at(&at)
			s = State{Pos: Vec3{0.5, 5, 0.5}, Flying: true}
		}
		s = run(s, c.in, at, c.w, 200)
		n := Step(s, &c.in, &at, c.w)
		near(t, c.what, math.Hypot(n.Pos[0]-s.Pos[0], n.Pos[2]-s.Pos[2])*20, c.want, 0.01)
	}
}

func TestJump(t *testing.T) {
	at := Default()
	in := Input{Jump: true}
	s := standing(0.5, 0, 0.5)
	for i, y := range []float64{0.42, 0.7532, 1.00134, 1.16611, 1.24919, 1.25220, 1.17676, 1.02443, 0.79674, 0.49520, 0.12129, 0, 0.42} {
		s = Step(s, &in, &at, stone())
		near(t, "height after a jump, tick "+string(rune('a'+i)), s.Pos[1], y, 1e-4)
	}
	s = standing(0.5, 0, 0.5)
	in = Input{Jump: true, Sprint: true, Move: ahead}
	s = Step(s, &in, &at, stone())
	near(t, "way of a sprint jump", s.Pos[2]-0.5, 0.2+0.1*1.3*0.98, 1e-4)
}

func TestLiquids(t *testing.T) {
	at := Default()
	pool := stone().fill(water(), -3, 0, -3, 3, 9, 40)
	s := run(State{Pos: Vec3{0.5, 8, 0.5}}, Input{}, at, pool, 60)
	near(t, "sinking", s.Vel[1], -0.025, 1e-4)
	s = run(State{Pos: Vec3{0.5, 1, 0.5}}, Input{Jump: true}, at, pool, 25)
	near(t, "rising", s.Vel[1], 0.135, 1e-3)
	in := Input{Move: ahead, Sprint: true}
	s = run(State{Pos: Vec3{0.5, 4, 0.5}}, in, at, pool, 60)
	if !s.Swimming || s.Pose != Lying {
		t.Error("a sprint under water is no swim")
	}
	near(t, "swimming", s.Vel[2]/0.9, 0.196, 1e-3)

	// At a wall with room above the player hops out; from 26.4 on only with the jump key.
	edge := stone().fill(water(), -3, 0, -3, 3, 0, 3).fill(full(0, 0.6), -3, 0, 1, 3, 0, 1)
	for _, key := range []bool{false, true} {
		at.HopKey = key
		s := State{Pos: Vec3{0.5, 0.5, 0.65}}
		top := 0.0
		for range 10 {
			s = Step(s, &Input{Move: ahead}, &at, edge)
			top = math.Max(top, s.Vel[1])
		}
		if (top > 0.29) == key {
			t.Errorf("hop key %v: fastest up %.3f", key, top)
		}
	}
}

func TestClimb(t *testing.T) {
	at := Default()
	w := stone().fill(full(0, 0.6), 0, 0, 1, 0, 9, 1).fill(inside(bdsphys.KindLadder), 0, 0, 0, 0, 9, 0)
	in := Input{Move: ahead}
	s := run(standing(0.5, 0, 0.6), in, at, w, 10)
	n := Step(s, &in, &at, w)
	near(t, "up a ladder", n.Pos[1]-s.Pos[1], 0.1176, 1e-6)
	s = run(State{Pos: Vec3{0.5, 8, 0.6}}, Input{}, at, w, 10)
	n = Step(s, &Input{}, &at, w)
	near(t, "down a ladder", n.Pos[1]-s.Pos[1], -0.15, 1e-6)
	n = run(s, Input{Shift: true}, at, w, 5)
	near(t, "held on a ladder", n.Pos[1], s.Pos[1], 1e-6)
	s.Gliding = true
	if n = Step(s, &Input{}, &at, w); n.Gliding {
		t.Error("still gliding on a ladder")
	}
}

func TestSteps(t *testing.T) {
	at := Default()
	in := Input{Move: ahead}
	for _, c := range []struct {
		h, up float64
	}{{0.5, 0.5}, {0.5625, 0.5625}, {0.6, 0}} {
		w := stone().fill(low(c.h), -2, 0, 1, 2, 0, 9)
		near(t, "stepped up", run(standing(0.5, 0, 0.5), in, at, w, 10).Pos[1], c.up, 1e-6)
	}
	// Sneaking, it stays on its block; without it falls.
	cliff := &flat{floor: Block{Block: bdsphys.Block{Air: true}}}
	cliff.fill(full(0, 0.6), 0, -1, 0, 0, -1, 0)
	s := run(standing(0.5, 0, 0.5), Input{Move: ahead, Shift: true}, at, cliff, 60)
	if s.Pos[1] != 0 || s.Pos[2] > 1.3 || s.Pos[2] < 1.2 {
		t.Error("sneaking at an edge ends at", s.Pos)
	}
	if s = run(standing(0.5, 0, 0.5), in, at, cliff, 20); s.Pos[1] >= 0 {
		t.Error("walks on air at", s.Pos)
	}
}

func TestBlocks(t *testing.T) {
	at := Default()
	fall := func(k bdsphys.Kind, in Input) State {
		s := State{Pos: Vec3{0.5, 3, 0.5}}
		w := &flat{floor: full(k, 0.6)}
		for range 40 {
			if s = Step(s, &in, &at, w); s.Pos[1] == 0 {
				break
			}
		}
		return s
	}
	hit := fall(0, Input{})
	if hit.Vel[1] > 0 {
		t.Error("bounces off stone")
	}
	slime, bed := fall(bdsphys.KindSlime, Input{}).Vel[1], fall(bdsphys.KindBed, Input{}).Vel[1]
	if slime < 0.5 || slime > 0.75 {
		t.Error("off slime at", slime)
	}
	near(t, "bed against slime", (bed/0.98+0.08)/(slime/0.98+0.08), 0.75, 1e-6)
	if v := fall(bdsphys.KindSlime, Input{Shift: true}).Vel[1]; v > 0 {
		t.Error("sneaking it bounces at", v)
	}

	honey := &flat{floor: Block{Block: bdsphys.Block{Air: true}}}
	side := full(bdsphys.KindHoney, 0.8)
	side.Shape = []Box{{0.0625, 0, 0.0625, 0.9375, 0.9375, 0.9375}}
	honey.fill(side, 0, -40, 1, 0, 40, 1)
	s := run(State{Pos: Vec3{0.5, 30, 0.7625}}, Input{Move: ahead}, at, honey, 40)
	near(t, "down the side of honey", s.Vel[1], -0.1274, 1e-4)

	web := stone().fill(inside(bdsphys.KindWeb), 0, 0, 0, 0, 5, 0)
	s = run(State{Pos: Vec3{0.5, 4, 0.5}}, Input{}, at, web, 5)
	n := Step(s, &Input{}, &at, web)
	near(t, "down in a web", n.Pos[1]-s.Pos[1], -0.0784*0.05, 1e-6)

	// Powder snow carries leather boots, and for a moment a player that falls far.
	snow := stone().fill(inside(bdsphys.KindPowderSnow), 0, 0, 0, 0, 3, 0)
	if s = run(standing(0.5, 4, 0.5), Input{}, at, snow, 20); s.Pos[1] > 3.8 {
		t.Error("stands on powder snow at", s.Pos[1])
	}
	at.Boots = true
	near(t, "leather boots on powder snow", run(standing(0.5, 4, 0.5), Input{}, at, snow, 20).Pos[1], 4, 1e-6)
}

// Where it cannot stand it stays low, and is slow.
func TestLowCeiling(t *testing.T) {
	at := Default()
	w := stone().fill(full(0, 0.6), -2, 2, 0, 2, 2, 20)
	w.fill(low(0.4), -2, 0, 1, 2, 0, 20)
	s := run(standing(0.5, 0, 0.5), Input{Move: ahead, Shift: true}, at, w, 60)
	near(t, "crouched in", s.Pos[1], 0.4, 1e-6)
	s = run(s, Input{Move: ahead}, at, w, 20)
	if s.Pose != Crouching || !s.Crouch {
		t.Error("stands up under a ceiling 1.6 high")
	}
	near(t, "speed there", s.Vel[2]/0.546*20, 1.295, 0.01)
	w = stone().fill(full(0, 0.6), -2, 1, -20, 2, 1, 20)
	s = State{Pos: Vec3{0.5, 0, 0.5}, Vel: Vec3{0, -0.0784, 0}, OnGround: true, Pose: Lying}
	s = run(s, Input{Move: ahead}, at, w, 30)
	if s.Pose != Lying {
		t.Error("stands up in a crawl space")
	}
	near(t, "crawling", s.Vel[2]/0.546*20, 1.295, 0.01)
}
