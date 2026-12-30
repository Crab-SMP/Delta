package javapack

import (
	"encoding/json"
	"testing"
)

func TestPaintListReply(t *testing.T) {
	var p paintList
	err := json.Unmarshal([]byte(`{"w":640,"h":360,"gs":1,"tex":[["textures/ui/x","InUserPackage",64,32]],
		"ops":[{"o":"q","c":2,"t":0,"d":[1,2,3,4],"s":[0,0,64,32],"col":2130706687},{"o":"t","c":3,"face":"default","h":8,"sh":1,"g":[[65,1,2,5,4294967295,1]]}]}`), &p)
	if err != nil {
		t.Fatal(err)
	}
	if p.Tex[0] != (paintTex{"textures/ui/x", "InUserPackage", 64, 32}) || p.Ops[0].O != paintQuad || p.Ops[1].G[0][0] != 65 {
		t.Fatalf("%+v", p)
	}
	if rgb, a := paintColour(p.Ops[0].Col); rgb != 0xFF0000 || a != 0x7F {
		t.Errorf("colour %06x %d", rgb, a)
	}
}
