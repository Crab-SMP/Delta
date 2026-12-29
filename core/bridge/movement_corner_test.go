package bridge

import (
	"testing"

	"github.com/go-gl/mathgl/mgl64"
)

// A client that went past a pillar's corner in z, where BDS's player goes past in x: it is set back in z
// by what it still walks until it hears of it, and BDS is told its own player's place.
func TestRoundCorner(t *testing.T) {
	p, _ := blockPlayer(t, map[[3]int]string{{6, 64, 6}: "stone", {6, 65, 6}: "stone"})
	m := &p.mv
	m.reset(mgl64.Vec3{5.7, 64, 5.8}, 0, 0)
	m.tpLag, m.lastPos = 2, mgl64.Vec3{5.6, 64, 5.65}
	m.lift = mgl64.Vec3{0.1, 0, -0.1}
	off := p.takeLift()
	isAt(t, "client", off, mgl64.Vec3{0.1, 0, -0.1 - 0.15*2})
	isAt(t, "told", m.pos.Add(off).Add(m.lift), mgl64.Vec3{5.8, 64, 5.7})
	// Beside a wall, with no room even then, nothing changes.
	m.lift = mgl64.Vec3{0.1, 0, 0.1}
	if off := p.takeLift(); off[0] != 0 {
		t.Errorf("pushed into the pillar by %v", off)
	}
}
