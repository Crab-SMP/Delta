package bridge

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"

	"delta/core/internal/javaphys"
)

type played struct {
	minutes                      float64
	steps, placed, moved, glides int
	corrections                  int
	fast, rise                   float64 // the most of watchRun
}

// playSome is a minute of somebody playing: runs, turns, strafes, jumps, taps the sprint, hits (Java brakes the attacker), is
// hit, is launched, on ground with steps, pillars and slabs. The way to the client has jitter.
func playSome(t *testing.T, seed uint64, kind string, lag [3]int, out *played) {
	r := rand.New(rand.NewPCG(seed, 7))
	m := map[[3]int]string{}
	box(m, "stone", -16, 63, -16, 63, 63, 63)
	if kind != "flat" {
		for range 60 {
			x, z := r.IntN(76)-14, r.IntN(76)-14
			switch r.IntN(3) {
			case 0:
				box(m, "stone", x, 64, z, x+r.IntN(5), 64, z+r.IntN(5))
			case 1:
				box(m, "stone", x, 64, z, x, 66, z)
			case 2:
				box(m, "stone", x, 64, z, x+3, 65, z+1)
			}
		}
	}
	at := mgl64.Vec3{24.5, 64, 24.5}
	for m[[3]int{int(at[0]), int(at[1]), int(at[2])}] != "" {
		at[1]++
	}
	l := newLoop(t, m, at, lag[0], lag[1])
	l.jitter, l.eager = lag[2], true
	keys, sprint := byte(0), false
	fast, rise := 0.0, 0.0
	for i := range 1200 {
		if i%7 == 0 && r.IntN(3) == 0 {
			keys = []byte{keyForward, keyForward, keyForward | keyLeft, keyForward | keyRight, keyLeft, keyRight, keyBackward, 0}[r.IntN(8)]
			if kind != "walk" && r.IntN(3) == 0 {
				keys |= keyJump
			}
		}
		l.yaw += float32(r.NormFloat64() * 9)
		if p := l.cli.Pos; p[0] < 0 || p[0] > 48 || p[2] < 0 || p[2] > 48 {
			l.yaw = float32(-math.Atan2(24-p[0], 24-p[2]) * 180 / math.Pi)
			keys = keyForward
		}
		sprint = keys&keyForward != 0 && (sprint || r.IntN(4) == 0)
		if kind == "fight" || kind == "pit" {
			if i%12 == 3 && r.IntN(4) > 0 { // an attack with the sprint
				if sprint {
					l.cli.Vel = javaphys.Vec3{l.cli.Vel[0] * 0.6, l.cli.Vel[1], l.cli.Vel[2] * 0.6}
				}
				sprint = false
			}
			if i%10 == 5 && r.IntN(3) == 0 {
				a := r.Float64() * 2 * math.Pi
				k := 0.3 + 0.35*r.Float64()
				l.hit(mgl32.Vec3{float32(k * math.Cos(a)), float32(0.3 + 0.15*r.Float64()), float32(k * math.Sin(a))})
			}
		}
		if kind == "pit" && i%90 == 60 {
			a := r.Float64() * 2 * math.Pi
			k := 1.5 * r.Float64()
			l.hit(mgl32.Vec3{float32(k * math.Cos(a)), float32(0.4 + 1.8*r.Float64()), float32(k * math.Sin(a))})
		}
		l.keys = keys
		l.step(sprint)
		fast, rise = max(fast, l.p.watch.mostFast), max(rise, l.p.watch.mostRise)
		p := l.p.mv.stats
		if l.p.mv.stats.inputs == 1 || i == 1199 || p.inputs == statsEvery-1 {
			out.placed += p.placed
			out.moved += p.moved
			out.glides += p.glides
			l.p.mv.stats.placed, l.p.mv.stats.moved, l.p.mv.stats.glides = 0, 0, 0
		}
	}
	out.minutes++
	out.steps += l.steps
	out.corrections += l.corrections
	out.fast, out.rise = max(out.fast, fast), max(out.rise, rise)
	for _, f := range NewFlags() {
		t.Errorf("%s, lag %v: an honest player was flagged: %s, %s", kind, lag, f.Check, f.Detail)
	}
}

func TestPlay(t *testing.T) {
	setOption(t, "movement", "relaxed")
	n := 12
	if v, err := strconv.Atoi(os.Getenv("CRAB_PLAYS")); err == nil {
		n = v
	}
	for _, kind := range []string{"flat", "walk", "ground", "fight", "pit"} {
		if only := os.Getenv("CRAB_PLAY"); only != "" && only != kind {
			continue
		}
		for _, lag := range [][3]int{{0, 1, 0}, {1, 1, 1}, {1, 2, 1}, {1, 4, 2}} {
			var o played
			for s := range n {
				playSome(t, uint64(s), kind, lag, &o)
			}
			fmt.Printf("play %-7s lag %v: a minute has %5.1f steps, moved %5.1f, placed %5.1f, eased %5.1f, corrections %5.1f, ran ahead %.2f, stayed up %.2f\n", kind, lag, float64(o.steps)/o.minutes, float64(o.moved)/o.minutes, float64(o.placed)/o.minutes, float64(o.glides)/o.minutes, float64(o.corrections)/o.minutes, o.fast, o.rise)
		}
	}
}
