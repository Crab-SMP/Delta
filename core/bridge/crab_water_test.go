package bridge

import (
	"fmt"
	"testing"

	"github.com/go-gl/mathgl/mgl64"
)

type swim struct {
	name  string
	bank  int // blocks the bank is above the water's own block
	keys  byte
	dash  bool
	deep  bool
	extra string // a plant on the water's edge
}

var swims = []swim{
	{"level bank, jump held", 0, keyForward | keyJump, false, true, ""}, {"level bank, sprint", 0, keyForward | keyJump, true, true, ""},
	{"level bank, no jump", 0, keyForward, false, true, ""}, {"shallow, jump held", 0, keyForward | keyJump, false, false, ""},
	{"shallow, sprint", 0, keyForward | keyJump, true, false, ""}, {"bank one up, jump held", 1, keyForward | keyJump, false, true, ""},
	{"bank one up, sprint", 1, keyForward | keyJump, true, true, ""}, {"shallow, one up", 1, keyForward | keyJump, false, false, ""},
	{"shallow, one up, sprint", 1, keyForward | keyJump, true, false, ""}, {"sideways, one up", 1, keyForward | keyLeft | keyJump, false, true, ""},
	{"lily pads", 0, keyForward | keyJump, true, true, "waterlily"}, {"lily pads, one up", 1, keyForward | keyJump, true, true, "waterlily"},
}

// Out of a pool, as at the edge of a swamp: the client gets out as it would alone, and is not put back.
func swimOut(t *testing.T, c swim, lag [2]int) (alone, out bool, moved int, where string) {
	m := map[[3]int]string{}
	box(m, "stone", 0, 55, 0, 47, 59, 47)
	box(m, "stone", 0, 60, 20, 47, 63+c.bank, 47)
	bottom := 60
	if !c.deep {
		box(m, "stone", 0, 60, 0, 47, 62, 19)
		bottom = 63
	}
	box(m, "water", 0, bottom, 0, 47, 63, 19)
	if c.extra != "" {
		box(m, c.extra, 0, 64, 14, 47, 64, 19)
	}
	run := func(free bool) (bool, int, string) {
		l := newLoop(t, m, mgl64.Vec3{24.5, float64(bottom), 10.5}, lag[0], lag[1])
		for i := range 220 {
			if i > 4 {
				l.keys = c.keys
			}
			if free {
				l.toCli = nil // nobody moves it
			}
			l.step(c.dash && i > 4)
			if free {
				l.toCli = nil
			}
			if l.cli.Pos[2] > 21 && l.cli.Pos[1] > 63.9 && l.srv.Pos[2] > 20.5 && l.srv.Pos[1] > 63.9 {
				return true, l.steps, fmt.Sprintf("out after %d ticks", i)
			}
		}
		return false, l.steps, fmt.Sprintf("client %.2f server %.2f", l.cli.Pos, l.srv.Pos)
	}
	alone, _, _ = run(true)
	out, moved, where = run(false)
	return alone, out, moved, where
}

func TestSwimOut(t *testing.T) {
	setOption(t, "movement", "relaxed")
	for _, c := range swims {
		for _, lag := range [][2]int{{0, 1}, {1, 3}} {
			_, out, moved, where := swimOut(t, c, lag)
			wants := c.bank == 0 && c.keys&keyJump != 0
			fmt.Printf("swim %-26s lag %v: wants %-5v out %-5v moved %d, %s\n", c.name, lag, wants, out, moved, where)
			if wants != out || moved > 3 {
				t.Errorf("%s, lag %v: gets out %v, should %v, moved %d times", c.name, lag, out, wants, moved)
			}
		}
	}
}
