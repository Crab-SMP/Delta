package bridge

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl64"

	"delta/core/internal/blocks"
)

func TestSweep(t *testing.T) {
	at := playerBox(mgl64.Vec3{0.5, 100.2, 0.5})
	slab := blocks.Box{0, 100, 1, 1, 100.5, 2}
	got := sweep(at, mgl64.Vec3{0, 0, 0.5}, []blocks.Box{slab}, 1, 0, 2)
	if math.Abs(got[2]-0.2) > 1e-9 {
		t.Fatalf("stopped after %v, want 0.2", got[2])
	}
	if got = sweep(at, mgl64.Vec3{0, bdsStep, 0.5}, []blocks.Box{slab}, 1, 0, 2); got[2] != 0.5 || got[1] != bdsStep {
		t.Fatalf("over the slab: %v", got)
	}
	if got = sweep(moved(at, got), mgl64.Vec3{0, -bdsStep, 0}, []blocks.Box{slab}, 1); math.Abs(got[1]-(100.5-100.2-bdsStep)) > 1e-9 {
		t.Fatalf("down onto the slab: %v", got)
	}
	if !overlaps(at, []blocks.Box{{0, 100, 0, 1, 101, 1}}) || overlaps(at, []blocks.Box{slab}) {
		t.Fatal("overlaps")
	}
}
