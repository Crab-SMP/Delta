package javapack

// A helmet or hat with a geometry of its own is worn in 3D: Java draws the item itself on the head
// of whoever wears it when its equippable component names no equipment asset, so the item gets a
// model of the geometry for the "head" display and keeps its flat icon everywhere else.

import (
	"slices"
	"strings"
)

// A Java head item is drawn at 0.625 around the middle of the head: a Bedrock point p (x mirrored,
// as models are) of a wearer whose head pivot is at y 24 is where display transform d has
// d = (p - headOrigin) * headScale.
const headScale = 1.6

var headOrigin = [3]float64{0, 28, 0}

// headwear makes the 3D model of head item id; false when it has no geometry of its own to show.
func (b *builder) headwear(id string) bool {
	a := b.attMain[id]
	if a == nil || isStdArmorGeo(pick(a.geometry)) {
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
	anim, _ := b.pose(a)
	els := headBones(g).elementsWith(affine{r: ident}, anim)
	if len(els) == 0 {
		return false
	}
	k, c := fit(els, true)
	tw, th := g.texW, g.texH
	if tw <= 0 || th <= 0 {
		tw, th = float64(tex.size.X), float64(tex.size.Y)
	}
	model := modelJSON(els, tex.id, tw, th)
	if !hasElements(model) {
		return false
	}
	var t [3]float64
	for i := range t {
		t[i] = headScale * (c[i] - headOrigin[i])
	}
	model["display"] = map[string]any{"head": display{rot: ident, t: t, s: headScale / k}.json()}

	safe := b.itemSafe[id]
	if safe == "" {
		safe = b.safeName("item", id)
		b.itemSafe[id] = safe
	}
	b.json("assets/"+Namespace+"/models/item/"+safe+"_worn.json", model)
	def := map[string]any{"type": "minecraft:model", "model": Namespace + ":item/" + safe + "_worn"}
	if b.itemFlat[id] {
		def = map[string]any{"type": "minecraft:select", "property": "minecraft:display_context",
			"cases":    []any{map[string]any{"when": "head", "model": def}},
			"fallback": map[string]any{"type": "minecraft:model", "model": Namespace + ":item/" + safe}}
	} else {
		b.res.ItemModels[id] = Namespace + ":" + safe
		b.res.Stats.Items++
	}
	b.json("assets/"+Namespace+"/items/"+safe+".json", map[string]any{"model": def})
	return true
}

// headBones is g with only the cubes that hang from its "head" bone, or g when it has no such
// bone with cubes: an armour geometry may carry the body's parts too, which Java cannot show on
// the head.
func headBones(g *geometry) *geometry {
	parent := map[string]string{}
	for i := range g.bones {
		parent[strings.ToLower(g.bones[i].Name)] = strings.ToLower(g.bones[i].Parent)
	}
	underHead := func(name string) bool {
		name = strings.ToLower(name)
		for range len(g.bones) + 1 {
			if name == "head" {
				return true
			}
			name = parent[name]
		}
		return false
	}
	out := *g
	out.bones = slices.Clone(g.bones)
	found := false
	for i := range out.bones {
		if !underHead(out.bones[i].Name) {
			out.bones[i].Cubes = nil
		} else if len(out.bones[i].Cubes) > 0 {
			found = true
		}
	}
	if !found {
		return g
	}
	return &out
}
