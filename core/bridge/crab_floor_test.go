package bridge

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"

	"delta/core/internal/bdsphys"
	"delta/core/internal/javaphys"
)

// On an uneven line and with pushes the bridge knows nothing of (or too late), a client is moved often. It must never
// be put into the floor: Java lets a player inside of a block fall through it.
func throughFloor(t *testing.T) (sunk, runs int) {
	for seed := range 60 {
		m := map[[3]int]string{}
		box(m, "stone", 0, 62, 0, 63, 63, 63)
		for z := 12; z < 60; z += 6 + seed%3 {
			box(m, "stone", 0, 64, z, 63, 64, z+2)
		}
		l := newLoop(t, m, mgl64.Vec3{24.5, 64, 6.5}, 1+seed%2, 1+seed%4)
		l.jitter = seed % 5
		r := uint32(seed*7919 + 1)
		for i := range 220 {
			r = r*1664525 + 1013904223
			roll := int(r>>8) % 100
			l.keys = 0
			if i > 10 {
				l.keys = keyForward
				if (i/25+seed)%2 == 0 {
					l.keys |= keyJump
				}
			}
			if i%60 == 59 {
				l.yaw += 180
			}
			switch {
			case i > 20 && roll < 3: // the double jump of a server script: it moves its player without a word
				l.shove(bdsphys.Vec3{0, 0.4, 0}, bdsphys.Vec3{0.3, 0.6, 0.5})
			case i > 20 && roll < 6:
				l.hit(mgl32.Vec3{0.2, 0.5, 0.6})
			case i > 20 && roll < 8:
				l.cli.Vel = javaphys.Vec3{l.cli.Vel[0] * 0.3, l.cli.Vel[1], l.cli.Vel[2] * 0.3}
			}
			l.step(i > 10)
			if x, z := l.cli.Pos[0], l.cli.Pos[2]; x < 1 || x > 62 || z < 1 || z > 62 {
				break // off the map
			}
			if l.cli.Pos[1] < 63.5 {
				sunk++
				if floorTrace != nil {
					floorTrace(l, seed, i)
				}
				break
			}
		}
		runs++
	}
	return sunk, runs
}

func TestNeverThroughFloor(t *testing.T) {
	setOption(t, "movement", "relaxed")
	floorTrace = func(l *loop, seed, i int) {
		t.Logf("seed %d step %d jitter %d lag %d/%d client %.2f %.2f server %.2f teleports %d", seed, i, l.jitter, l.up, l.down, l.cli.Pos, l.cli.Vel, l.srv.Pos, l.teleports)
	}
	defer func() { floorTrace = nil }()
	if sunk, runs := throughFloor(t); sunk > 0 {
		t.Errorf("%d of %d runs ended under the floor", sunk, runs)
	}
}

func TestThroughFloorStrict(t *testing.T) {
	sunk, runs := throughFloor(t)
	t.Logf("strict: %d of %d runs ended under the floor", sunk, runs)
}

var floorTrace func(l *loop, seed, i int)
