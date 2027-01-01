package javapack

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"math"
	"testing"
)

// A helmet with its own geometry is a 3D model on the head and keeps its icon elsewhere.
func TestHeadwear(t *testing.T) {
	files := map[string][]byte{
		"manifest.json":              []byte(`{"header":{"name":"T"}}`),
		"textures/item_texture.json": []byte(`{"texture_data":{"hat":{"textures":"textures/items/hat"}}}`),
		"textures/items/hat.png":     pngOf(t, 16, 16),
		"textures/models/hat.png":    pngOf(t, 64, 64),
		"attachables/hat.json": []byte(`{"format_version":"1.10.0","minecraft:attachable":{"description":{"identifier":"t:hat",
			"textures":{"default":"textures/models/hat"},"geometry":{"default":"geometry.t_hat"}}}}`),
		// A box that is the head (8 wide, from y 24 to 32), and a body cube that stays off it.
		"models/entity/hat.geo.json": []byte(`{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.t_hat","texture_width":64,"texture_height":64},
			"bones":[{"name":"head","pivot":[0,24,0],"cubes":[{"origin":[-4,24,-4],"size":[8,8,8],"uv":[0,0]}]},
			{"name":"body","pivot":[0,24,0],"cubes":[{"origin":[-4,12,-2],"size":[8,12,4],"uv":[16,16]}]}]}]}`),
	}
	z := zipOf(t, files)
	s, err := ReadSource(bytes.NewReader(z), int64(len(z)), "u", "1", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Convert(&Input{Packs: []*Source{s}, Items: []Item{{ID: "t:hat", Data: map[string]any{"components": map[string]any{
		"minecraft:wearable": map[string]any{"slot": "slot.armor.head"}, "minecraft:icon": map[string]any{"texture": "hat"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if e := res.ItemEquip["t:hat"]; e.Slot != "head" || e.Asset != "" {
		t.Fatalf("equip %+v", e)
	}
	zr, err := zip.NewReader(bytes.NewReader(res.Zip), int64(len(res.Zip)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := zr.Open("assets/delta/models/item/t/hat_worn.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Elements []struct{ From, To [3]float64 }
		Display  struct{ Head struct{ Translation, Scale [3]float64 } }
	}
	if err := json.NewDecoder(f).Decode(&m); err != nil {
		t.Fatal(err)
	}
	if len(m.Elements) != 1 {
		t.Fatalf("%d elements", len(m.Elements))
	}
	// On Java's head: the box must land on the head's own 8 pixels, y -8..0 about its pivot.
	d := m.Display.Head
	for i, want := range [3][2]float64{{-4, 4}, {-8, 0}, {-4, 4}} {
		a := d.Translation[i] + d.Scale[i]*(m.Elements[0].From[i]-8)
		c := d.Translation[i] + d.Scale[i]*(m.Elements[0].To[i]-8)
		var lo, hi float64
		switch i {
		case 0, 2:
			sign := []float64{-0.625, 0, 0.625}[i]
			lo, hi = math.Min(sign*a, sign*c), math.Max(sign*a, sign*c)
		case 1:
			lo, hi = -4-0.625*c, -4-0.625*a
		}
		if math.Abs(lo-want[0]) > 0.01 || math.Abs(hi-want[1]) > 0.01 {
			t.Fatalf("axis %d: %v..%v, want %v", i, lo, hi, want)
		}
	}
}
