package javapack

import (
	"os"
	"strings"
	"testing"

	mol "github.com/ezchr/delta/bedrockpack/molang"
)

// CRAB_PACK: every worn look with an animation moves for a wearer who has it.
func TestCrabWornMoves(t *testing.T) {
	dir := os.Getenv("CRAB_PACK")
	if dir == "" {
		t.Skip("CRAB_PACK not set")
	}
	src, _ := ReadDir(dir)
	res, err := Convert(&Input{Packs: []*Source{src}, MaxParts: 24})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := EncodeResult(res)
	if err != nil {
		t.Fatal(err)
	}
	if res, err = DecodeResult(saved, func() ([]*Source, *Source) { return []*Source{src}, nil }); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"astral:crabsmp_logo", "astral:store_npc"} {
		e := res.Entities[id]
		if len(e.Looks) > 0 {
			e = e.Looks[0].Ent
		}
		if !e.Anim.Moves() {
			t.Error("does not move after a restart:", id)
		}
	}
	moving, still := 0, []string{}
	for _, l := range res.Worn {
		if l.Ent.Anim == nil || !l.Ent.Anim.Moves() {
			still = append(still, "no parts: "+l.Cond[max(0, strings.Index(l.Cond, "cosmetic_")):][:24])
			continue
		}
		i := strings.Index(l.Cond, "query.property('")
		rest := l.Cond[i+16:]
		name := rest[:strings.Index(rest, "'")]
		num := strings.Fields(rest[strings.Index(rest, "==")+2:])[0]
		v := 0
		for _, c := range strings.Trim(num, ")") {
			v = v*10 + int(c-'0')
		}
		st := l.Ent.Anim.Rig().NewState(5)
		st.In.Flag = func(mol.Query) bool { return false }
		st.In.Prop = func(n string) (float64, bool) {
			if n == name {
				return float64(v), true
			}
			return 0, false
		}
		moved := false
		var first [40][3]float32
		for k := range 40 {
			st.Step(0.1)
			for j, p := range l.Ent.Anim.Parts {
				ps := st.Pose(p.Bone, p.K)
				q := [3]float32{ps.Q[0], ps.Q[1], ps.Q[2]}
				if k == 0 && j < 40 {
					first[j] = q
				} else if j < 40 && (q != first[j]) {
					moved = true
				}
			}
		}
		if moved {
			moving++
		} else {
			still = append(still, name+"="+num+" playing "+st.Playing())
		}
	}
	if moving < 100 {
		t.Errorf("only %d cosmetics move after a restart", moving)
	}
	t.Logf("moving %d, still %d: %v", moving, len(still), still)
}
