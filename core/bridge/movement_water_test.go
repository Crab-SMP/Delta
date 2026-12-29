package bridge

import (
	"testing"

	"github.com/go-gl/mathgl/mgl64"
)

// BDS throws a player up at the edge of a pool as soon as its box 0.6 higher is out of the water, also
// at a wall that goes on; the client gets the rest of that rise.
func TestOutOfThePool(t *testing.T) {
	for _, c := range []struct {
		name string
		wall int // the top block of the wall
		top  int // and of the water
		out  bool
	}{{"edge", 65, 65, true}, {"high wall", 68, 65, true}, {"deep", 68, 68, false}} {
		blocks := map[[3]int]string{}
		for x := 0; x < 16; x++ {
			for z := 0; z < 16; z++ {
				blocks[[3]int{x, 62, z}] = "stone"
				for y := 63; y <= max(c.top, c.wall); y++ {
					if z >= 10 && y <= c.wall {
						blocks[[3]int{x, y, z}] = "stone"
					} else if z < 10 && y <= c.top {
						blocks[[3]int{x, y, z}] = "water"
					}
				}
			}
		}
		p, _ := blockPlayer(t, blocks)
		m := &p.mv
		m.keys = keyForward | keyJump
		pos := mgl64.Vec3{8.5, 64.5, 9.7}
		m.reset(pos, 0, 0)
		m.keys, m.onGround, m.hCollision = keyForward|keyJump, false, true
		out, moved := false, 0.0
		for i := 0; i < 25; i++ {
			m.lastPos = m.at()
			m.pos[1] += 0.04 // the client swims up
			before := m.pos[1]
			p.assistWater()
			moved = max(moved, m.pos[1]-before+m.lift[1])
			out = out || m.water.exit
		}
		if out != c.out {
			t.Errorf("%s: thrown up %v at %v", c.name, out, m.pos)
		}
		if c.out && moved < 0.1 {
			t.Errorf("%s: the client was moved by %v only", c.name, moved)
		}
	}
}
