package blocks

import "testing"

func TestBoxes(t *testing.T) {
	p, err := NewPalette(nil, true)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	panes := 0
	for i, s := range p.States {
		b, j, ok := p.Boxes(uint32(i))
		if noBoxes[s.Name] {
			if ok {
				t.Fatalf("an answer for %s", s.Name)
			}
			continue
		}
		if !ok {
			t.Fatalf("no boxes for %s %v: shapes.bin.gz has to be made again", s.Name, s.Properties)
		}
		if q := s.Properties; s.Name == "minecraft:cobblestone_wall" && q["wall_connection_type_west"] == "short" && q["wall_connection_type_south"] == "short" &&
			q["wall_connection_type_north"] == "none" && q["wall_connection_type_east"] == "none" {
			// BDS has one box around both arms.
			if len(b) != 1 || b[0] != (Box{0, 0, 0.25, 0.75, 1.5, 1}) || len(j) < 2 {
				t.Fatal(b, j)
			}
		}
		if q := s.Properties; s.Name == "minecraft:glass_pane" && q["minecraft:connection_east"] == uint8(1) && q["minecraft:connection_west"] == uint8(0) &&
			q["minecraft:connection_north"] == uint8(0) && q["minecraft:connection_south"] == uint8(0) {
			if panes++; len(b) != 1 || b[0][0] != 0.5 || len(j) != 1 || j[0][0] != 0.4375 {
				t.Fatal(b, j)
			}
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
	if panes != 1 {
		t.Error("glass panes connected to the east only:", panes)
	}
}
