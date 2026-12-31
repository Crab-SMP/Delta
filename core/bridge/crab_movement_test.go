package bridge

import (
	"fmt"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"

	"delta/core/internal/javaphys"
)

func setOption(t *testing.T, key, val string) {
	t.Helper()
	was, had := cfg.Options[key]
	if cfg.Options == nil {
		cfg.Options = map[string]string{}
	}
	cfg.Options[key] = val
	t.Cleanup(func() {
		if had {
			cfg.Options[key] = was
		} else {
			delete(cfg.Options, key)
		}
	})
}

// A fight on flat ground and up and down steps: the client runs, jumps, hits (Java brakes the attacker and
// ends the sprint, Bedrock does not) and is hit. Counted is how often it is moved by the bridge.
func fight(t *testing.T, name string, keys byte, attack, hurt int, steps bool, lag [2]int) (moves int, worst, tail float64, corrections int) {
	m := map[[3]int]string{}
	box(m, "stone", 0, 63, 0, 63, 63, 63)
	if steps {
		for z := 20; z < 60; z += 8 {
			box(m, "stone", 0, 64, z, 63, 64, z+3)
		}
	}
	l := newLoop(t, m, mgl64.Vec3{24.5, 64, 24.5}, lag[0], lag[1])
	back := 0
	for i := range 200 {
		l.keys = 0
		run := i >= 10 && i < 150
		sprint := run && keys&keyForward != 0
		if run {
			l.keys = keys
		}
		if run && i%50 == 49 { // turns round to stay on the map
			l.yaw += 180
		}
		if run && attack > 0 && i%attack == 0 {
			l.cli.Vel = javaphys.Vec3{l.cli.Vel[0] * 0.6, l.cli.Vel[1], l.cli.Vel[2] * 0.6}
			sprint = false
		}
		if run && hurt > 0 && i%hurt == 5 {
			l.hit(mgl32.Vec3{0.1, 0.36, -0.3})
			back++
		}
		l.step(sprint)
	}
	fmt.Printf("fight %-22s lag %v: moved %d times (%d hits), largest step %.3f, corrections %d, apart at the end %.3f\n", name, lag, l.steps, back, l.worstMove, l.corrections, l.tail)
	return l.steps, l.worstMove, l.tail, l.corrections
}

func fights(t *testing.T, limit int, far float64) {
	for _, c := range []struct {
		name         string
		keys         byte
		attack, hurt int
		steps        bool
	}{{"sprint hits", keyForward, 12, 0, false}, {"jump hits", keyForward | keyJump, 12, 0, false}, {"sidestep hits", keyForward | keyLeft, 12, 0, false},
		{"hits and hurt", keyForward, 12, 14, false}, {"jumps, hits and hurt", keyForward | keyJump, 12, 14, false},
		{"run over steps", keyForward | keyJump, 0, 0, true}, {"fight on steps", keyForward | keyJump, 12, 17, true}} {
		for _, lag := range [][2]int{{0, 1}, {1, 2}, {1, 4}} {
			moves, _, tail, corrections := fight(t, c.name, c.keys, c.attack, c.hurt, c.steps, lag)
			if limit >= 0 && (moves > limit || tail > far || corrections > 0) {
				t.Errorf("%s, lag %v: moved %d times, %.2f apart at the end, %d corrections", c.name, lag, moves, tail, corrections)
			}
		}
	}
}

func TestFightStrict(t *testing.T) { fights(t, -1, 0) }

func TestFightRelaxed(t *testing.T) {
	setOption(t, "movement", "relaxed")
	fights(t, 2, 0.1)
}
