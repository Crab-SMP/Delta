package javapack

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	mol "github.com/ezchr/delta/bedrockpack/molang"
)

// The outline of every worn model as the client draws it, against the geometry's own.
func TestCrabWornPlace(t *testing.T) {
	if os.Getenv("CRAB_PACK") == "" {
		t.Skip("CRAB_PACK not set")
	}
	src, _ := ReadDir(os.Getenv("CRAB_PACK"))
	res, err := Convert(&Input{Packs: []*Source{src}, MaxParts: 24})
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(res.Zip), int64(len(res.Zip)))
	read := func(n string, v any) bool {
		f, err := zr.Open(n)
		if err != nil {
			return false
		}
		defer f.Close()
		return json.NewDecoder(f).Decode(v) == nil
	}
	geos := map[string]*geometry{}
	raw, _ := os.ReadFile(os.Getenv("CRAB_PACK") + "/models/entity/cosmetics/cosmetic_rig.geo.json")
	parseGeometries(raw, geos)
	type model struct {
		Parent   string
		Elements []struct {
			From, To [3]float64
			Rotation *struct {
				Origin  [3]float64
				Axis    string
				Angle   float64
				X, Y, Z float64
			}
		}
	}
	corners := func(m *model, f func([3]float64)) {
		for _, e := range m.Elements {
			for i := range 8 {
				v := [3]float64{}
				for a := range 3 {
					v[a] = e.From[a]
					if i>>a&1 == 1 {
						v[a] = e.To[a]
					}
				}
				if r := e.Rotation; r != nil {
					x, y, z := r.X, r.Y, r.Z
					switch r.Axis {
					case "x":
						x = r.Angle
					case "y":
						y = r.Angle
					case "z":
						z = r.Angle
					}
					rot := rotZ(z).mul(rotY(y)).mul(rotX(x))
					v = rotAbout(r.Origin, rot).apply(v)
				}
				f(v)
			}
		}
	}
	for _, l := range res.Worn {
		if l.Ent.Anim == nil || !l.Ent.Anim.Moves() {
			continue
		}
		st := l.Ent.Anim.Rig().NewState(5)
		st.In.Flag = func(mol.Query) bool { return false }
		st.In.Prop = func(n string) (float64, bool) { return 0, false }
		st.Step(0)
		lo, hi := [3]float64{99, 99, 99}, [3]float64{-99, -99, -99}
		for _, p := range l.Ent.Anim.Parts {
			ps := st.Pose(p.Bone, p.K)
			var def struct {
				Model struct {
					Entries []struct {
						Threshold int
						Model     struct{ Model string }
					}
				}
			}
			if !read("assets/delta/items/"+strings.TrimPrefix(p.Model, "delta:")+".json", &def) {
				t.Fatal("no item ", p.Model)
			}
			if p.Index >= len(def.Model.Entries) {
				fmt.Println("SHORT", l.Cond[len(l.Cond)-60:], p.Model, p.Index, len(def.Model.Entries), len(l.Ent.Anim.Parts))
				continue
			}
			var m model
			name := def.Model.Entries[p.Index].Model.Model
			for {
				m = model{}
				if !read("assets/delta/models/"+strings.TrimPrefix(name, "delta:")+".json", &m) {
					t.Fatal("no model ", name)
				}
				if m.Parent == "" {
					break
				}
				name = m.Parent
			}
			q := [4]float64{float64(ps.Q[0]), float64(ps.Q[1]), float64(ps.Q[2]), float64(ps.Q[3])}
			corners(&m, func(v [3]float64) {
				// item_display: the model about (8,8,8), turned by 180 degrees about y? kept as the display draws it
				u := [3]float64{(v[0] - 8) / 16 * float64(ps.S[0]), (v[1] - 8) / 16 * float64(ps.S[1]), (v[2] - 8) / 16 * float64(ps.S[2])}
				tx, ty, tz := 2*(q[1]*u[2]-q[2]*u[1]), 2*(q[2]*u[0]-q[0]*u[2]), 2*(q[0]*u[1]-q[1]*u[0])
				w := [3]float64{u[0] + q[3]*tx + q[1]*tz - q[2]*ty, u[1] + q[3]*ty + q[2]*tx - q[0]*tz, u[2] + q[3]*tz + q[0]*ty - q[1]*tx}
				for a := range 3 {
					w[a] += float64(ps.T[a])
					lo[a], hi[a] = math.Min(lo[a], w[a]), math.Max(hi[a], w[a])
				}
			})
		}
		// the geometry with the same look: found by its name in the condition's order
		best, off := "", 99.0
		for id, g := range geos {
			gl, gh := [3]float64{99, 99, 99}, [3]float64{-99, -99, -99}
			for _, e := range g.elements() {
				o := model{}
				o.Elements = make([]struct {
					From, To [3]float64
					Rotation *struct {
						Origin  [3]float64
						Axis    string
						Angle   float64
						X, Y, Z float64
					}
				}, 1)
				o.Elements[0].From, o.Elements[0].To = e.from, e.to
				r := rotZ(e.rz).mul(rotY(e.ry)).mul(rotX(e.rx))
				corners(&o, func(v [3]float64) {
					if e.rotated {
						v = rotAbout(e.origin, r).apply(v)
					}
					for a := range 3 {
						gl[a], gh[a] = math.Min(gl[a], v[a]/16), math.Max(gh[a], v[a]/16)
					}
				})
			}
			if d := math.Abs(gl[1]-lo[1]) + math.Abs(gh[1]-hi[1]); d < off {
				best, off = id, d
			}
		}
		c := l.Cond[strings.Index(l.Cond, "crab:cosmetic")+5:]
		fmt.Printf("%.24s y %.2f..%.2f x %.2f..%.2f z %.2f..%.2f best %s off %.2f\n", c, lo[1], hi[1], lo[0], hi[0], lo[2], hi[2], strings.TrimPrefix(best, "geometry.cosmetic_rig."), off)
	}
}
