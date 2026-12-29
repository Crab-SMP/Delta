package bdsphys

import "testing"

// pushAt is a player at x, y, z moved by the pistons given.
func pushAt(w World, x, y, z float32, list ...Piston) State {
	s := blocksState(x, y, z, true)
	at := Default()
	t := &tick{s: &s, in: &Input{}, at: &at, w: w}
	t.pistons(list)
	return s
}

func TestPushPistonAhead(t *testing.T) {
	step := Piston{From: Box{-0.5, 0, 0, 0.5, 1, 1}, To: Box{0, 0, 0, 1, 1, 1}, Dir: Vec3{1, 0, 0}}
	s := pushAt(blocksWorld{}, 1.2, 0, 0.5, step)
	blocksNear(t, "pushed clear of the block", s.Pos[0], 1.3)
	blocksNear(t, "velocity", s.Vel[0], 0)

	step.Slime = true
	s = pushAt(blocksWorld{}, 1.2, 0, 0.5, step)
	blocksNear(t, "thrown by slime", s.Vel[0], 1)

	s = pushAt(blocksWorld{}, 1.4, 0, 0.5, step)
	blocksNear(t, "out of reach", s.Pos[0], 1.4)

	wall := blocksWorld{}.fill(2, 0, 0, 2, 1, 0, Block{Boxes: blocksFull})
	s = pushAt(wall, 1.2, 0, 0.5, Piston{From: Box{0.5, 0, 0, 1.5, 1, 1}, To: Box{1, 0, 0, 2, 1, 1}, Dir: Vec3{1, 0, 0}})
	blocksNear(t, "stopped by a wall", s.Pos[0], 1.7)
}

func TestPushPistonCarry(t *testing.T) {
	step := Piston{From: Box{0, 0, 0, 1, 1, 1}, To: Box{0.5, 0, 0, 1.5, 1, 1}, Dir: Vec3{1, 0, 0}}
	s := pushAt(blocksWorld{}, 0.5, 1, 0.5, step)
	blocksNear(t, "carried", s.Pos[0], 1)
	blocksNear(t, "height", s.Pos[1], 1)

	// The middle of the feet beside the block: only the box's edge is over it.
	s = pushAt(blocksWorld{}, -0.1, 1, 0.5, step)
	blocksNear(t, "not carried at the edge", s.Pos[0], -0.1)

	step.Head = true
	s = pushAt(blocksWorld{}, 0.5, 1, 0.5, step)
	blocksNear(t, "the head carries nothing", s.Pos[0], 0.5)
}

func TestPushPistonUp(t *testing.T) {
	step := Piston{From: Box{0, -0.5, 0, 1, 0.5, 1}, To: Box{0, 0, 0, 1, 1, 1}, Dir: Vec3{0, 1, 0}}
	s := pushAt(blocksWorld{}, 0.5, 0.5, 0.5, step)
	blocksNear(t, "lifted", s.Pos[1], 1)
}
