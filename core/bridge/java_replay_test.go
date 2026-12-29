package bridge

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"delta/core/internal/bdsphys"
	"delta/core/internal/javaphys"
)

type javaLane struct {
	*recLane
	java map[uint32]javaphys.Block
}

func (l *javaLane) JavaBlock(x, y, z int) javaphys.Block {
	i, ok := l.at[[3]int{x, y, z}]
	if !ok {
		return javaphys.Block{Block: bdsphys.Block{Air: true}}
	}
	b, ok := l.java[i]
	if !ok {
		b, _ = javaphys.FromPalette(l.w.pal, i)
		l.java[i] = b
	}
	return b
}

// TestJavaReplay compares javaphys with where the client was in the recordings, one tick at a time (the
// places are what the bridge told the server: its own shifts are in them).
func TestJavaReplay(t *testing.T) {
	if os.Getenv("PHYS_LANES") == "" {
		t.Skip("no recordings")
	}
	w := readLanes(t, os.Getenv("PHYS_LANES"))
	only := regexp.MustCompile(os.Getenv("PHYS_ONLY"))
	show := os.Getenv("PHYS_SHOW") != ""
	errs := map[string][]float64{}
	logs, _ := filepath.Glob(filepath.Join(os.Getenv("PHYS_LOGS"), "*.log"))
	for _, f := range logs {
		name := strings.TrimSuffix(filepath.Base(f), ".log")
		if w.scen[name] == "" || !only.MatchString(name) {
			continue
		}
		in := readInputs(f)
		if len(in) < 20 {
			continue
		}
		lane := &javaLane{w.lanes[w.scen[name]], map[uint32]javaphys.Block{}}
		at := javaphys.Default()
		at.Creative = !strings.HasPrefix(name, "flsv")
		s := javaphys.State{Pos: javaphys.Vec3(in[0].pos), Vel: javaphys.Vec3{0, -0.0784, 0}, OnGround: true}
		if show {
			fmt.Println("==", name)
		}
		jump := false
		for i := 1; i < len(in); i++ {
			r := &in[i]
			has := func(f string) bool { return r.flags[f] }
			if has("JumpPressed") {
				jump = true
			} else if has("JumpReleased") {
				jump = false
			}
			if has("StartFly") {
				s.Flying = true
			} else if has("StopFly") {
				s.Flying = false
			}
			ji := javaphys.Input{Yaw: r.in.Yaw, Jump: jump, Shift: has("SneakDown") || has("WantDownSlow"), Sprint: has("Sprinting")}
			for k := range ji.Move {
				if v := float64(r.in.Move[k]); math.Abs(v) > 0.05 {
					ji.Move[k] = math.Copysign(1, v)
				}
			}
			if v := r.in.Teleport; v != nil {
				s = javaphys.State{Pos: javaphys.Vec3(f64(*v)), OnGround: true, Flying: s.Flying}
			}
			if v := r.in.Motion; v != nil {
				s.Vel = javaphys.Vec3(f64(*v))
			}
			s = javaphys.Step(s, &ji, &at, lane)
			d := r.pos.Sub([3]float64(s.Pos))
			if show {
				fmt.Printf("%4d jav %.4f %.4f %.4f v %.4f %.4f %.4f %v%v cli %.4f %.4f %.4f off %7.4f %7.4f %7.4f %s\n", r.tick, s.Pos[0], s.Pos[1], s.Pos[2], s.Vel[0], s.Vel[1], s.Vel[2], b2i(s.OnGround), b2i(s.HorizontalHit), r.pos[0], r.pos[1], r.pos[2], d[0], d[1], d[2], r.raw)
			}
			errs[name] = append(errs[name], d.Len())
			if d.Len() > 1e-4 {
				s.Pos = javaphys.Vec3(r.pos)
			}
		}
	}
	var names []string
	var all []float64
	exact := 0
	for n, e := range errs {
		names, all = append(names, n), append(all, e...)
		if m := stats(e); strings.HasPrefix(strings.TrimSpace(m), "0.000") {
			exact++
		}
	}
	sort.Slice(names, func(i, j int) bool { return stats(errs[names[i]]) < stats(errs[names[j]]) })
	for _, n := range names {
		fmt.Printf("%-22s %5d %s\n", n, len(errs[n]), stats(errs[n]))
	}
	fmt.Println("ALL", len(all), stats(all), "under 0.001:", exact, "of", len(names))
}
