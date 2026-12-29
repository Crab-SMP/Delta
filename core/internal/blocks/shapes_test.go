package blocks

import "testing"

func TestBoxes(t *testing.T) {
	p, err := NewPalette(nil, true)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i, s := range p.States {
		b, j, ok := p.Boxes(uint32(i))
		if !ok {
			if s.Name == "minecraft:scaffolding" || s.Name == "minecraft:powder_snow" || s.Name == "minecraft:moving_block" ||
				s.Name == "minecraft:pointed_dripstone" || s.Name == "minecraft:sulfur_spike" || s.Name == "minecraft:bamboo" {
				continue
			}
			t.Fatalf("no boxes for %s %v: shapes.bin.gz has to be made again", s.Name, s.Properties)
		}
		if seen[s.Name] {
			continue
		}
		seen[s.Name] = true
		switch s.Name {
		case "minecraft:stone":
			if len(b) != 1 || b[0] != (Box{0, 0, 0, 1, 1, 1}) || len(j) != 1 {
				t.Fatal(b, j)
			}
		case "minecraft:chest":
			if b[0][0] != 0.025 || j[0][0] != 0.0625 {
				t.Fatal(b, j)
			}
		}
	}
}
