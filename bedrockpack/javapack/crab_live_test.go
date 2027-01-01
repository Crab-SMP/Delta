package javapack

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/ezchr/delta/bedrockpack/particles"
)

// TestLiveEffects plays the boss effects of an unpacked pack (CRAB_PACK) with the variables the engine gives them.
// CRAB_OUT: what is shown every 2 ticks, for preview/effects.py.
func TestLiveEffects(t *testing.T) {
	dir := os.Getenv("CRAB_PACK")
	if dir == "" {
		t.Skip("CRAB_PACK is not set")
	}
	src, err := ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Convert(&Input{Packs: []*Source{src}})
	if err != nil {
		t.Fatal(err)
	}
	type V = map[string]float64
	gold := func(v V) V { v["tint.r"], v["tint.g"], v["tint.b"] = 1, 0.72, 0.2; return v }
	type frame struct {
		Kind, Sheet string
		At          [3]float64
		W, H, Turn  float64
		Colour      uint32
		Tile        int
	}
	shown := map[string][][]frame{}
	for _, c := range []struct {
		id              string
		vars            V
		sprites, specks int // at least
		reach           float64
	}{
		{"crab:boss_warn", gold(V{"radius": 4, "time": 1.5}), 1, 0, 0.1},
		{"crab:boss_path", gold(V{"dx": 1, "dz": 0, "len": 12, "width": 1.5, "count": 7, "run": 0.35, "time": 1.5}), 6, 0, 12.5},
		{"crab:boss_shock", gold(V{"radius": 8, "time": 0.6}), 1, 0, 0.1},
		{"crab:boss_wake", gold(V{"radius": 8, "time": 0.6}), 20, 0, 12},
		{"crab:boss_burst", gold(V{"count": 30, "speed": 6}), 0, 30, 6},
		{"crab:boss_slash", gold(V{"yaw": 90, "sweep": 140, "reach": 4, "lift": 1}), 0, 60, 5},
		{"crab:boss_gather", gold(V{"radius": 4, "rate": 60, "time": 1}), 0, 50, 5},
		{"crab:boss_pillar", gold(V{"width": 1, "height": 4, "time": 1}), 1, 0, 5},
		{"crab:boss_flame", V{"count": 24, "radius": 4, "size": 1, "row": 1}, 24, 0, 6},
		{"crab:boss_wall", V{"radius": 20, "rate": 200, "size": 1.5, "row": 3, "time": 3}, 200, 0, 24},
		{"crab:boss_wave", V{"dx": 1, "dz": 0, "speed": 10, "width": 2, "row": 0, "time": 1.5}, 60, 0, 22},
		{"crab:boss_volley", V{"radius": 12, "count": 200, "height": 11, "speed": 26, "safe": 3, "x0": 0, "z0": 0, "x1": 999, "z1": 999, "x2": 999, "z2": 999, "x3": 999, "z3": 999}, 60, 0, 30},
		{"crab:boss_debris", gold(V{"count": 20, "radius": 2, "speed": 5}), 0, 20, 9},
		{"crab:boss_link", gold(V{"dx": 1, "dy": 0, "dz": 0, "speed": 14, "life": 0.7, "time": 1}), 0, 15, 12},
		{"crab:rift_tear", V{"height": 2, "time": 1.5}, 1, 0, 3},
		{"crab:rift_void", V{"radius": 4, "time": 3}, 1, 0, 0.1},
		{"crab:colossus_motes", nil, 0, 50, 5},
		{"crab:knight_rage", nil, 50, 0, 5},
		{"crab:fist_trail", nil, 0, 5, 3},
	} {
		e := res.Particles[c.id]
		if e == nil || e.Live == nil {
			t.Errorf("%s is not worked out while it plays", c.id)
			continue
		}
		var sprites []*particles.Sprite
		var born []int
		var specks []frame
		var at []int
		tick := 0
		m := &particles.Emitters{Set: res.Particles}
		m.Show = func(e *particles.Effect, pos [3]float64, d particles.Draw, _ uint32) {
			specks, at = append(specks, frame{Kind: "dust", At: pos, W: float64(e.Size) * 0.1125, Colour: e.Colour & 0xffffff}), append(at, tick)
		}
		m.Sprite = func(s *particles.Sprite) { sprites, born = append(sprites, s), append(born, tick) }
		if !m.StartWith(c.id, 0, c.vars, func() ([3]float64, bool) { return [3]float64{}, true }) {
			t.Errorf("%s does not start", c.id)
		}
		for tick = 1; tick <= 100; tick++ {
			m.Tick()
		}
		if len(sprites) < c.sprites || len(specks) < c.specks {
			t.Errorf("%s: %d sprites, %d specks; want %d and %d", c.id, len(sprites), len(specks), c.sprites, c.specks)
		}
		far := 0.0
		check := func(f frame) {
			d := math.Sqrt(f.At[0]*f.At[0] + f.At[1]*f.At[1] + f.At[2]*f.At[2])
			far = max(far, d)
			if math.IsNaN(d) || f.W < 0 || f.W > 30 {
				t.Errorf("%s: %+v", c.id, f)
			}
		}
		out := make([][]frame, 50)
		for i, s := range sprites {
			if s.Sheet == "" || res.Particles[c.id].Live.Cols < 1 {
				t.Errorf("%s has no picture", c.id)
			}
			for a := 0; a < s.Life; a++ {
				l := s.At(a)
				f := frame{"sprite", s.Sheet, l.At, l.W, l.H, l.Turn, l.Colour, l.Tile}
				f.Kind += string(rune('0' + s.Facing))
				check(f)
				if g := born[i] + a; g%2 == 0 && g/2 < len(out) {
					out[g/2] = append(out[g/2], f)
				}
			}
		}
		for i, f := range specks {
			check(f)
			for a := 0; a < 6; a++ {
				if g := at[i] + a; g%2 == 0 && g/2 < len(out) {
					out[g/2] = append(out[g/2], f)
				}
			}
		}
		if far > c.reach {
			t.Errorf("%s reaches %.1f", c.id, far)
		}
		shown[c.id] = out
		t.Logf("%-22s %3d sprites %3d specks, %4.1f away", c.id, len(sprites), len(specks), far)
	}
	n := 0
	for id, e := range res.Particles {
		if e.Live != nil {
			n++
			if _, ok := shown[id]; !ok {
				t.Log("also live:", id, e.Live.Sheet)
			}
		}
	}
	t.Log(n, "live of", len(res.Particles))
	if f := os.Getenv("CRAB_OUT"); f != "" {
		b, _ := json.Marshal(shown)
		_ = os.WriteFile(f, b, 0o644)
	}
	data, err := EncodeResult(res)
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecodeResult(data, func() ([]*Source, *Source) { return nil, nil })
	if err != nil || back.Particles["crab:boss_warn"] == nil || back.Particles["crab:boss_warn"].Live == nil {
		t.Errorf("a kept pack has no live effects: %v", err)
	}
}
