package javapack

import "image/color"

// Armour of an add-on that hangs on the player's bones by "binding": its boxes are counted from the bone, not
// from the feet. A helmet with a shape of its own is worn as an item: Java draws the model of a head item that
// has no equipment asset on the head, whatever its shape.

// boundShift is how far up a bound piece's boxes are from where the classic armour has them.
var boundShift = map[string]float64{"head": 24, "chest": 10}

// shifted is a geometry moved up.
func (g *geometry) shifted(up float64) *geometry {
	out := *g
	out.bones = append([]geoBone(nil), g.bones...)
	for i := range out.bones {
		b := &out.bones[i]
		b.Pivot[1] += up
		b.Cubes = append([]geoCube(nil), b.Cubes...)
		for j := range b.Cubes {
			b.Cubes[j].Origin[1] += up
			if p := b.Cubes[j].Pivot; p != nil {
				q := *p
				q[1] += up
				b.Cubes[j].Pivot = &q
			}
		}
	}
	return &out
}

// headItem gives a helmet drawn with its own geometry a model for the head.
func (b *builder) headItem(id string) bool {
	a := b.attMain[id]
	if a == nil || !b.itemFlat[id] || b.itemSafe[id] == "" {
		return false
	}
	g := b.geos[pick(a.geometry)]
	if g == nil {
		return false
	}
	tex, ok := b.textureAt("item", a.root, texDefault(a.textures))
	if !ok {
		return false
	}
	els := g.elements()
	if len(els) == 0 {
		return false
	}
	k, c := fit(els, true)
	if c[1] > 20 {
		c[1] -= 24 // counted from the feet after all
	}
	tw, th := g.texW, g.texH
	if tw <= 0 || th <= 0 {
		tw, th = float64(tex.size.X), float64(tex.size.Y)
	}
	m := modelJSON(els, tex.id, tw, th)
	// Java draws a head item at 0.625 of its size about the middle of the head.
	const unit = 1 / 0.625
	s := r3(min(unit/k, 4))
	m["display"] = map[string]any{"head": map[string]any{"scale": []float64{s, s, s},
		"translation": []float64{r3(c[0] * unit), r3((c[1] - 4) * unit), r3(c[2] * unit)}}}
	safe := b.itemSafe[id]
	b.json("assets/"+Namespace+"/models/item/"+safe+"_worn.json", m)
	b.json("assets/"+Namespace+"/items/"+safe+".json", map[string]any{"model": map[string]any{
		"type": "minecraft:select", "property": "minecraft:display_context",
		"cases":    []any{map[string]any{"when": "head", "model": map[string]any{"type": "minecraft:model", "model": Namespace + ":item/" + safe + "_worn"}}},
		"fallback": map[string]any{"type": "minecraft:model", "model": Namespace + ":item/" + safe},
	}})
	return true
}

var skinWhite = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
