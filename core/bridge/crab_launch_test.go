package bridge

import (
	"fmt"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
)

// A double jump as the server's script makes it: a strong push in the air. The client gets it a ping later and flies the
// same arc behind the server's player; it may not be put anywhere for that.
func TestLaunchRelaxed(t *testing.T) {
	setOption(t, "movement", "relaxed")
	flat, hill := map[[3]int]string{}, map[[3]int]string{}
	box(flat, "stone", -16, 63, -16, 63, 63, 63)
	box(hill, "stone", -16, 63, -16, 63, 63, 63)
	box(hill, "stone", -16, 64, -16, 63, 73, 6) // off a cliff, and over steps
	box(hill, "stone", 0, 64, 24, 63, 65, 30)
	for h, m := range []map[[3]int]string{flat, hill} {
		for _, c := range []struct {
			keys byte
			hold bool
		}{{0, false}, {keyForward, false}, {keyForward | keyLeft, false}, {keyForward, true}} {
			for _, lag := range [][2]int{{0, 1}, {1, 2}, {1, 4}} {
				l := newLoop(t, m, mgl64.Vec3{8.5, 64 + 10*float64(h), 4.5}, lag[0], lag[1])
				l.eager = true
				placed, moved := 0, 0
				for i := range 180 {
					if l.keys = c.keys; i >= 145 {
						l.keys = 0
					}
					if i >= 10 && i < 13 || c.hold && i >= 10 && i < 145 {
						l.keys |= keyJump
					}
					if i == 17 || i == 80 {
						l.hit(mgl32.Vec3{0.4, 0.9, 1.6})
					}
					l.step(l.keys&keyForward != 0)
					placed, moved = max(placed, l.p.mv.stats.placed), max(moved, l.p.mv.stats.moved)
					if i == 60 {
						l.yaw += 180
					}
				}
				fmt.Printf("launch ground %d keys %d hold %v lag %v: steps %d largest %.2f moved %d placed %d corrections %d tail %.3f\n", h, c.keys, c.hold, lag, l.steps, l.worstMove, moved, placed, l.corrections, l.tail)
				if placed > 0 || l.steps > 1 || l.worstMove > 1.6 || l.tail > 0.15 {
					t.Errorf("ground %d, keys %d, hold %v, lag %v: placed %d times, largest step %.2f, %.2f apart at the end", h, c.keys, c.hold, lag, placed, l.worstMove, l.tail)
				}
			}
		}
	}
}
