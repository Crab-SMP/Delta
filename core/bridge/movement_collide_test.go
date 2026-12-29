package bridge

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl64"
)

func block(x, y, z float64) aabb {
	return aabb{mgl64.Vec3{x, y, z}, mgl64.Vec3{x + 1, y + 1, z + 1}}
}

func isAt(t *testing.T, what string, got, want mgl64.Vec3) {
	t.Helper()
	if got.Sub(want).Len() > 1e-3 {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

// A jump past the corner of a post, from the lab: Java takes z first and slides past, BDS x first.
func TestCollideOrder(t *testing.T) {
	post := []aabb{block(5, 1, 18)}
	pos, v := mgl64.Vec3{6.3187, 1.1661, 17.5143}, mgl64.Vec3{-0.0806, 0.0831, 0.3072}
	java, left, _ := collideJava(post, pos, v, false)
	isAt(t, "java", java, mgl64.Vec3{-0.0187, 0.0831, 0.3072})
	isAt(t, "java speed", left, mgl64.Vec3{0, 0.0831, 0.3072})
	bds, left, _ := collideBedrock(post, pos, v, false)
	isAt(t, "bds", bds, mgl64.Vec3{-0.0806, 0.0831, 0.1857})
	isAt(t, "bds speed", left, mgl64.Vec3{-0.0806, 0.0831, 0})
}

// Landing beside a slab: BDS steps onto it from the height of before the tick; a full block is too high
// for both.
func TestCollideStep(t *testing.T) {
	boxes := []aabb{block(0, 0, 0), {mgl64.Vec3{0, 1, 1}, mgl64.Vec3{1, 1.5, 2}}, block(0, 0, 1)}
	pos, v := mgl64.Vec3{0.5, 1.2, 0.6}, mgl64.Vec3{0, -0.3, 0.25}
	got, _, ground := collideBedrock(boxes, pos, v, false)
	isAt(t, "bds onto a slab", got, mgl64.Vec3{0, 0.3, 0.25})
	if !ground {
		t.Error("not on the ground on the slab")
	}
	got, _, _ = collideJava(boxes, pos, v, false)
	isAt(t, "java onto a slab", got, mgl64.Vec3{0, 0.3, 0.25})
	boxes[1].max[1] = 2
	got, _, _ = collideBedrock(boxes, pos, v, false)
	isAt(t, "bds at a block", got, mgl64.Vec3{0, -0.2, 0.1})
	if math.Abs(got[1]+0.2) > 1e-6 {
		t.Error("landing height", got[1])
	}
}

// Positions from BDS are float32: a player at a wall can be a hair inside of it and still stops there.
func TestCollideFloat32(t *testing.T) {
	for _, at := range []float64{0, 1000, -1000, 20000} {
		wall := []aabb{{mgl64.Vec3{at, 0, -5}, mgl64.Vec3{at + 1, 5, 5}}}
		for _, off := range []float64{-bodyHalf, 1 + bodyHalf} { // west of it, east of it
			pos := mgl64.Vec3{float64(float32(at + off)), 0, 0}
			v := mgl64.Vec3{math.Copysign(0.07, -off), 0, 0.07}
			if got, _, _ := collideBedrock(wall, pos, v, true); math.Abs(got[0]) > slack(at) || got[2] != 0.07 {
				t.Errorf("wall at %v, player at %v: moved %v", at, pos[0], got)
			}
		}
	}
}

// The slack for rounded positions must not let a player through the thinnest block, a pane's side.
func TestCollideThin(t *testing.T) {
	for _, at := range []float64{0, 1000, 10000, 100000, 1000000} {
		pane := []aabb{{mgl64.Vec3{at + 0.4375, 0, -5}, mgl64.Vec3{at + 0.5625, 5, 5}}}
		pos := mgl64.Vec3{float64(float32(at + 0.4375 - bodyHalf)), 0, 0}
		for range 40 {
			got, _, _ := collideBedrock(pane, pos, mgl64.Vec3{0.28, 0, 0}, true)
			next := pos.Add(got)
			pos[0] = float64(float32(next[0]))
		}
		if pos[0] > at+0.4375-bodyHalf+slack(at) {
			t.Errorf("pane at %v: the player got to %v", at, pos[0])
		}
	}
}
