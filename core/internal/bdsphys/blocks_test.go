package bdsphys

import "testing"

// blocksWorld is a stone floor with its top at 0 and the blocks set on it.
type blocksWorld map[[3]int]Block

var blocksFull = []Box{{0, 0, 0, 1, 1, 1}}

func (w blocksWorld) Block(x, y, z int) Block {
	if b, ok := w[[3]int{x, y, z}]; ok {
		return b
	}
	if y == -1 {
		return Block{Boxes: blocksFull, Solid: true}
	}
	return Block{Air: true}
}

func (w blocksWorld) fill(x0, y0, z0, x1, y1, z1 int, b Block) blocksWorld {
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			for z := z0; z <= z1; z++ {
				w[[3]int{x, y, z}] = b
			}
		}
	}
	return w
}

func blocksState(x, y, z float32, ground bool) State {
	return State{Pos: Vec3{x, y, z}, Width: 0.6, Height: 1.8, OnGround: ground}
}

func blocksNear(t *testing.T, what string, got, want float32) {
	t.Helper()
	if abs(got-want) > 2e-4 {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

var (
	blocksWeb    = Block{Kind: KindWeb}
	blocksSnow   = Block{Kind: KindPowderSnow}
	blocksHoney  = Block{Kind: KindHoney, Friction: 0.8, Boxes: []Box{{0.0625, 0, 0.0625, 0.9375, 1, 0.9375}}}
	blocksSlime  = Block{Kind: KindSlime, Friction: 0.8, Boxes: blocksFull}
	blocksBed    = Block{Kind: KindBed, Boxes: []Box{{0, 0, 0, 1, 0.5625, 1}}}
	blocksCarpet = Block{Boxes: []Box{{0, 0, 0, 1, 0.0625, 1}}}
)

func TestBlocksWeb(t *testing.T) {
	w := blocksWorld{}.fill(0, 0, 2, 0, 1, 3, blocksWeb)
	at := Default()
	in := &Input{Move: [2]float32{0, 1}}
	s := blocksState(0.5, 0, 0.5, true)

	for i := 0; !s.Slowed; i++ {
		if i > 40 {
			t.Fatal("never reached the web")
		}
		s = Step(s, in, &at, w)
	}
	if s.Pos[2]+0.3 <= 2.001 {
		t.Fatalf("slowed before reaching in: %v", s.Pos[2])
	}
	if s.Vel[2] <= 0.05 {
		t.Fatalf("no speed to drop: %v", s.Vel[2])
	}
	before := s
	s = Step(s, in, &at, w)
	blocksNear(t, "first move in the web", s.Pos[2]-before.Pos[2], (before.Vel[2]+0.098)*0.25)
	blocksNear(t, "velocity after it", s.Vel[2], 0)

	before = s
	s = Step(s, in, &at, w)
	blocksNear(t, "walking in the web", s.Pos[2]-before.Pos[2], 0.098*0.25)

	for i := 0; s.Slowed; i++ {
		if i > 200 {
			t.Fatal("never left the web")
		}
		s = Step(s, in, &at, w)
	}
	before = s
	s = Step(s, in, &at, w)
	blocksNear(t, "first move out", s.Pos[2]-before.Pos[2], 0.098)
}

func TestBlocksWebEdge(t *testing.T) {
	w := blocksWorld{}.fill(1, 0, 0, 1, 1, 0, blocksWeb)
	at := Default()
	for _, c := range []struct {
		x    float32
		want bool
	}{{0.6995, false}, {0.702, true}} {
		s := Step(blocksState(c.x, 0, 0.5, true), &Input{}, &at, w)
		if s.Slowed != c.want {
			t.Errorf("at %v slowed %v", c.x, s.Slowed)
		}
	}
}

func TestBlocksPowderSnow(t *testing.T) {
	w := blocksWorld{}.fill(0, 0, 0, 0, 2, 0, blocksSnow)
	at := Default()
	s := blocksState(0.5, 2, 0.5, false)
	s = Step(s, &Input{}, &at, w)
	if !s.Slowed || s.Slow != (Vec3{0.9, 1.5, 0.9}) {
		t.Fatalf("slowing %v %v", s.Slowed, s.Slow)
	}
	before := s
	s = Step(s, &Input{}, &at, w)
	blocksNear(t, "sinking", s.Pos[1]-before.Pos[1], before.Vel[1]*1.5)
	blocksNear(t, "velocity after it", s.Vel[1], -0.0784)
	before = s
	s = Step(s, &Input{}, &at, w)
	blocksNear(t, "sinking on", s.Pos[1]-before.Pos[1], -0.1176)
}

func TestBlocksHoneyTop(t *testing.T) {
	w := blocksWorld{}.fill(-1, -1, -1, 1, -1, 30, blocksHoney)
	at := Default()
	in := &Input{Move: [2]float32{0, 1}}
	s := blocksState(0.5, 0, 0.5, true)
	var step float32
	for range 20 {
		before := s
		s = Step(s, in, &at, w)
		step = s.Pos[2] - before.Pos[2]
	}
	blocksNear(t, "walking on honey", step, 0.05928)
}

func TestBlocksHoneySide(t *testing.T) {
	w := blocksWorld{}.fill(1, 0, 0, 1, 12, 0, blocksHoney)
	at := Default()
	s := blocksState(1.0625-0.3, 8, 0.5, false)
	var fell float32
	for range 10 {
		before := s
		s = Step(s, &Input{}, &at, w)
		fell = s.Pos[1] - before.Pos[1]
	}
	blocksNear(t, "sliding down", fell, -0.12)
	blocksNear(t, "fall distance", s.FallDistance, 0)
}

func blocksLand(t *testing.T, w blocksWorld, in *Input) (before, after State) {
	t.Helper()
	at := Default()
	s := blocksState(0.5, 3, 0.5, false)
	for range 60 {
		before = s
		s = Step(s, in, &at, w)
		if s.CollidedY {
			return before, s
		}
	}
	t.Fatal("never landed")
	return
}

func TestBlocksBounce(t *testing.T) {
	for _, c := range []struct {
		name  string
		w     blocksWorld
		sneak bool
		back  float32
		speed float32 // after gravity: only for the part of the tick after the contact
	}{
		{"slime", blocksWorld{}.fill(0, -1, 0, 0, -1, 0, blocksSlime), false, 1, 0.59601843},
		{"bed", blocksWorld{}.fill(0, 0, 0, 0, 0, 0, blocksBed), false, 0.75, 0.39396486},
		{"carpet on slime", blocksWorld{}.fill(0, -1, 0, 0, -1, 0, blocksSlime).fill(0, 0, 0, 0, 0, 0, blocksCarpet), false, 1, 0.5888602},
		{"slime, sneaking", blocksWorld{}.fill(0, -1, 0, 0, -1, 0, blocksSlime), true, 0, -0.0784},
		{"stone", blocksWorld{}, false, 0, -0.0784},
	} {
		before, s := blocksLand(t, c.w, &Input{Sneak: c.sneak, StartSneak: c.sneak})
		blocksNear(t, c.name, s.Bounced[1], -before.Vel[1]*c.back)
		blocksNear(t, c.name+" velocity", s.Vel[1], c.speed)
	}
}

func TestBlocksWeaving(t *testing.T) {
	at := Default()
	at.Weaving = true
	s := Step(blocksState(0.5, 0, 0.5, true), &Input{}, &at, blocksWorld{}.fill(0, 0, 0, 0, 0, 0, blocksWeb))
	if s.Slow != (Vec3{0.5, 0.25, 0.5}) {
		t.Errorf("in a web: %v", s.Slow)
	}
	// Without a web the effect changes nothing.
	bush := Block{Kind: KindBerryBush}
	s = Step(blocksState(0.5, 0, 0.5, true), &Input{}, &at, blocksWorld{}.fill(0, 0, 0, 0, 0, 0, bush))
	if s.Slow != (Vec3{0.8, 0.75, 0.8}) {
		t.Errorf("in a bush: %v", s.Slow)
	}
	w := blocksWorld{}.fill(0, 0, 0, 0, 0, 0, blocksWeb).fill(0, 1, 0, 0, 1, 0, bush)
	s = Step(blocksState(0.5, 0, 0.5, true), &Input{}, &at, w)
	if s.Slow != (Vec3{0.25, 0.05, 0.25}) {
		t.Errorf("in a web and a bush: %v", s.Slow)
	}
}

// A player that lands on slime and slides off it in the same tick bounces: the block it met counts, although
// nothing is under it any more.
func TestBlocksBounceOffEdge(t *testing.T) {
	w := blocksWorld{}.fill(-3, -1, -3, 3, -1, 5, Block{Air: true}).fill(0, -1, 0, 0, -1, 0, blocksSlime)
	at := Default()
	s := blocksState(0.5, 0.1, 1.2, false)
	s.Vel = Vec3{0, -0.5, 0.4}
	after := Step(s, &Input{}, &at, w)
	if after.Pos[2]-0.3 < 1 {
		t.Fatal("still over the slime at", after.Pos)
	}
	blocksNear(t, "speed up", after.Vel[1], 0.42703688)
}

// Slime or honey drags only where its box holds the point 0.2 under the feet: not through a gap under a
// trapdoor closed against the top of its block.
func TestBlocksDragNeedsTheBlockUnderFoot(t *testing.T) {
	trapdoor := Block{Boxes: []Box{{0, 0.8125, 0, 1, 1, 1}}}
	w := blocksWorld{}.fill(0, -1, 0, 0, -1, 0, blocksHoney).fill(0, 0, 0, 0, 0, 0, trapdoor)
	at := Default()
	s := blocksState(0.5, 1, 0.5, true)
	s.Vel = Vec3{0, -0.0784, 0.1}
	s = Step(s, &Input{}, &at, w)
	blocksNear(t, "speed on the trapdoor", s.Vel[2], 0.1*0.546)
}

// The fall is taken away only while the head is not above the honey block.
func TestBlocksHoneyHead(t *testing.T) {
	at := Default()
	for _, c := range []struct {
		top  int
		want bool
	}{{8, true}, {12, false}} {
		w := blocksWorld{}.fill(1, 0, 0, 1, c.top-1, 0, blocksHoney)
		s := blocksState(1.0625-0.3, 7.5, 0.5, false)
		s.Vel[1], s.FallDistance = -0.0784, 5
		s = Step(s, &Input{}, &at, w)
		if kept := s.FallDistance != 0; kept != c.want {
			t.Errorf("honey up to %d: fall distance %v", c.top, s.FallDistance)
		}
	}
}
