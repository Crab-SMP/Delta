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

	"github.com/go-gl/mathgl/mgl64"

	"delta/core/internal/bdsphys"
)

// TestPhysicsPairing looks for the inputs each server row took by the package itself (0 to 3, and ticks the
// server makes up without one), to tell a wrong rule from a wrong pairing. Its distances are the smallest
// there can be, not the package's. PHYS_EMPTY=1 allows made-up ticks,
// PHYS_EMPTY=2 made-up ticks that are taken back once an input is there.
func TestPhysicsPairing(t *testing.T) {
	if os.Getenv("PHYS_LANES") == "" {
		t.Skip("no recordings")
	}
	w := readLanes(t, os.Getenv("PHYS_LANES"))
	only := regexp.MustCompile(os.Getenv("PHYS_ONLY"))
	empties := os.Getenv("PHYS_EMPTY") != ""
	logs, _ := filepath.Glob(filepath.Join(os.Getenv("PHYS_LOGS"), "*.bds"))
	sort.Strings(logs)
	var sum, n float64
	var frozen, made int
	for _, f := range logs {
		name := strings.TrimSuffix(filepath.Base(f), ".bds")
		lane := w.scen[name]
		if lane == "" || !only.MatchString(name) {
			continue
		}
		rows, in := readRows(f), readInputs(strings.TrimSuffix(f, ".bds")+".log")
		if len(rows) < 20 || len(in) < 20 {
			continue
		}
		at := bdsphys.Default()
		at.Creative = !strings.HasPrefix(name, "flsv")
		e, fr, mk := pairing(w.lanes[lane], rows, in, &at, empties)
		if len(e) == 0 {
			continue
		}
		s := append([]float64(nil), e...)
		sort.Float64s(s)
		var m float64
		for _, x := range s {
			m += x
		}
		sum, n, frozen, made = sum+m, n+float64(len(s)), frozen+fr, made+mk
		fmt.Printf("%-22s %5d rows  mean %.4f  95%% %.4f  largest %.4f  frozen %d made up %d\n", name, len(s), m/float64(len(s)), s[len(s)*95/100], s[len(s)-1], fr, mk)
	}
	fmt.Printf("ALL %.0f rows mean %.4f frozen %d made up %d\n", n, sum/n, frozen, made)
}

type pairPath struct {
	s            bdsphys.State
	cost         float64
	errs         []float64
	log          []string
	frozen, made int
}

func pairing(w bdsphys.World, rows []recRow, in []recInput, at *bdsphys.Attributes, empties bool) ([]float64, int, int) {
	first := 0
	for first < len(rows)-1 && !(rows[first].ground && rows[first].moved.Len() < 1e-4) {
		first++
	}
	if first > len(rows)-10 {
		first = 0
	}
	undone := os.Getenv("PHYS_EMPTY") == "2"
	paths := map[int]*pairPath{}
	for j := range in {
		if d := in[j].pos.Sub(rows[first].pos).Len(); d < 0.6 {
			// The speed is not recorded: what the last move leaves of it.
			o := rows[first]
			v := mgl64.Vec3{o.moved[0] * 0.546, restFall, o.moved[2] * 0.546}
			if !o.ground {
				v = mgl64.Vec3{o.moved[0] * 0.91, (o.moved[1] - 0.08) * 0.98, o.moved[2] * 0.91}
			}
			paths[j] = &pairPath{cost: d * 0.05, s: bdsphys.State{Pos: f32(rows[first].pos), Vel: f32(v), OnGround: rows[first].ground, Width: 0.6, Height: 1.8, Credit: 0.5,
				Sprinting: in[j].flags["Sprinting"], Sneaking: in[j].flags["Sneaking"]}}
		}
	}
	for i := first + 1; i < len(rows); i++ {
		next := map[int]*pairPath{}
		same := rows[i].pos == rows[i-1].pos
		for j, p := range paths {
			try := func(s bdsphys.State, k int, pen float64, fr, mk int, back *bdsphys.State) {
				if j+k >= len(in) {
					return
				}
				d := f64(s.Pos).Sub(rows[i].pos).Len()
				c := p.cost + min(d, 1) + pen
				if o := next[j+k]; o != nil && o.cost <= c {
					return
				}
				was := s.Pos
				if back != nil { // a made-up tick: seen, and taken back
					s = *back
				} else if d > 1e-4 {
					s.Pos = f32(rows[i].pos)
				}
				q := &pairPath{s: s, cost: c, frozen: p.frozen + fr, made: p.made + mk}
				q.errs = append(p.errs[:len(p.errs):len(p.errs)], d)
				if os.Getenv("PHYS_SHOW") != "" {
					l := fmt.Sprintf("in %4d +%d %s sim %.4f vel %.4f g%v srv %.4f moved %.4f cli %.4f mv %v %s", in[j+k].tick, k, [2]string{"", "MADE"}[mk], was, s.Vel, b2i(s.OnGround), rows[i].pos, rows[i].moved, in[j+k].pos, in[j+k].in.Move, in[j+k].raw)
					q.log = append(p.log[:len(p.log):len(p.log)], fmt.Sprintf("%.4f ", d)+l)
				}
				next[j+k] = q
			}
			if same {
				try(p.s, 0, 0, 1, 0, nil)
			}
			for mk := 0; mk <= b2i(empties); mk++ {
				s := p.s
				pen := 0.0
				if mk == 1 {
					e := bdsphys.Input{Yaw: in[min(j, len(in)-1)].in.Yaw, Pitch: in[min(j, len(in)-1)].in.Pitch}
					s = bdsphys.Step(s, &e, at, w)
					pen = 0.004
					if undone {
						try(s, 0, pen, 0, 1, &p.s)
						continue
					}
					try(s, 0, pen, 0, 1, nil)
				}
				for k := 1; k <= 3 && j+k < len(in); k++ {
					s = bdsphys.Step(s, &in[j+k].in, at, w)
					try(s, k, pen+0.002*math.Abs(float64(k-1)), 0, mk, nil)
				}
			}
		}
		// Only the likely ones go on.
		best := math.Inf(1)
		for _, p := range next {
			best = min(best, p.cost)
		}
		for j, p := range next {
			if p.cost > best+1.5 {
				delete(next, j)
			}
		}
		if len(next) == 0 {
			break
		}
		paths = next
	}
	var p *pairPath
	for _, o := range paths {
		if p == nil || o.cost < p.cost {
			p = o
		}
	}
	if p == nil {
		return nil, 0, 0
	}
	for _, l := range p.log {
		fmt.Println(l)
	}
	return p.errs, p.frozen, p.made
}
