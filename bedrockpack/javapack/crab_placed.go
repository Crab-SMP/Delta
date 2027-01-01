package javapack

import (
	"regexp"
	"strings"
)

// Custom blocks that do not fill their cell (plushies, a mailbox). On the spare full blocks of blocks.go the floor under
// them is not drawn (the client leaves out faces next to a full block), they stand in the dark and have one look for
// all their states. So the block is a spare state of a block that hides nothing, with an empty model, and an item
// display stands in it with the model, the turn and the texture of the state (bridge/crab_blocks.go).

// PlacedRule is a permutation of a block: in states that have all of When, Model ("": as before) and Turn (quarter turns
// to the left seen from above, -1: as before) hold. Later rules win.
type PlacedRule struct {
	When  map[string]string
	Model string
	Turn  int
}

// Placed is how such a block is drawn.
type Placed struct {
	Model string // the item model of a state no rule is for
	Dim   uint8  // the light it takes away
	Rules []PlacedRule
}

const hollowBlock = "minecraft:azalea_leaves" // full collision, breaks by hand, hides no face

func hollowCandidates() []Slot {
	var out []Slot
	for _, d := range []string{"1", "2", "3", "4", "5", "6"} {
		for _, per := range []string{"false", "true"} {
			out = append(out, Slot{Block: hollowBlock, State: map[string]string{"distance": d, "persistent": per, "waterlogged": "false"}, Solid: true, Hollow: true})
		}
	}
	return out
}

var stateTest = regexp.MustCompile(`^\s*q(?:uery)?\.block_state\('([^']+)'\)\s*==\s*'?([\w:.-]+)'?\s*$`)

// readCondition reads a permutation's condition when it is equalities joined by &&.
func readCondition(c string) (map[string]string, bool) {
	out := map[string]string{}
	for _, part := range strings.Split(c, "&&") {
		m := stateTest.FindStringSubmatch(strings.Trim(strings.TrimSpace(part), "()"+" "))
		if m == nil {
			if m = stateTest.FindStringSubmatch(part); m == nil {
				return nil, false
			}
		}
		out[m[1]] = m[2]
	}
	return out, true
}

// fillsCell reports whether a block with a geometry of its own is as big as its cell.
func fillsCell(comps map[string]any) bool {
	if l, ok := comps["minecraft:light_dampening"].(map[string]any); ok && num(l["lightLevel"]) < 15 {
		return false
	}
	box, ok := comps["minecraft:collision_box"].(map[string]any)
	if !ok {
		return true
	}
	list, _ := box["boxes"].([]any)
	if len(list) == 0 {
		return true
	}
	for _, e := range list {
		b, _ := e.(map[string]any)
		if num(b["maxX"])-num(b["minX"]) >= 15.9 && num(b["maxY"])-num(b["minY"]) >= 15.9 && num(b["maxZ"])-num(b["minZ"]) >= 15.9 {
			return true
		}
	}
	return false
}

// placed draws a block as a display in an empty block; false when it is none for that.
func (b *builder) placed(bl Block, comps map[string]any) bool {
	g, _ := comps["minecraft:geometry"].(map[string]any)
	geo, _ := g["identifier"].(string)
	if geo == "" || b.geos[geo] == nil || b.hollow() < 0 || !collisionSolid(comps) || fillsCell(comps) {
		return false
	}
	base, ok := b.placedModel(bl.Name, "", comps)
	if !ok {
		return false
	}
	out := Placed{Model: base, Dim: 15}
	if l, ok := comps["minecraft:light_dampening"].(map[string]any); ok {
		out.Dim = uint8(max(0, min(15, num(l["lightLevel"]))))
	}
	perms, _ := bl.Props["permutations"].([]any)
	for i, e := range perms {
		m, _ := e.(map[string]any)
		cond, _ := m["condition"].(string)
		pc, _ := m["components"].(map[string]any)
		when, ok := readCondition(cond)
		if !ok {
			b.res.Stats.miss("block %s: condition %q not understood", bl.Name, cond)
			continue
		}
		r := PlacedRule{When: when, Turn: -1}
		if t, ok := pc["minecraft:transformation"].(map[string]any); ok {
			r.Turn = (int(num(t["RY"]))%4 + 4) % 4
		}
		if mi, ok := pc["minecraft:material_instances"]; ok {
			changed := map[string]any{"minecraft:geometry": comps["minecraft:geometry"], "minecraft:material_instances": mi}
			if model, ok := b.placedModel(bl.Name, "_"+string(rune('a'+i%26)), changed); ok {
				r.Model = model
			}
		}
		if r.Turn >= 0 || r.Model != "" {
			out.Rules = append(out.Rules, r)
		}
	}
	if b.res.Placed == nil {
		b.res.Placed = map[string]Placed{}
	}
	b.res.Placed[bl.Name] = out
	if _, ok := b.res.ItemModels[bl.Name]; !ok {
		b.res.ItemModels[bl.Name] = base
	}
	return true
}

// placedModel writes a model of the block and the item definition a display shows it with.
func (b *builder) placedModel(name, suffix string, comps map[string]any) (string, bool) {
	model, ok := b.blockModel(name+suffix, comps)
	if !ok {
		return "", false
	}
	safe := b.safeName("item", name+suffix)
	b.json("assets/"+Namespace+"/items/"+safe+".json", map[string]any{
		"model": map[string]any{"type": "minecraft:model", "model": model},
	})
	return Namespace + ":" + safe, true
}

// hollow is the slot of the empty block all of them stand in, -1 without one. The first call writes its look.
func (b *builder) hollow() int {
	if b.hollowSlot != 0 {
		return b.hollowSlot - 1
	}
	for i, s := range b.in.Slots {
		if !s.Hollow {
			continue
		}
		b.hollowSlot = i + 1
		b.res.Hollow = i
		empty := Namespace + ":block/hollow"
		b.json("assets/"+Namespace+"/models/block/hollow.json", map[string]any{"textures": map[string]any{"particle": "minecraft:block/white_wool"}})
		var rest []any
		for _, d := range []string{"1", "2", "3", "4", "5", "6", "7"} {
			for _, per := range []string{"false", "true"} {
				for _, wet := range []string{"false", "true"} {
					st := map[string]string{"distance": d, "persistent": per, "waterlogged": wet}
					if stateKey(st) != s.Key() {
						rest = append(rest, st)
					}
				}
			}
		}
		b.json("assets/minecraft/blockstates/"+strings.TrimPrefix(hollowBlock, "minecraft:")+".json", map[string]any{"multipart": []any{
			map[string]any{"when": map[string]any{"OR": rest}, "apply": map[string]any{"model": "minecraft:block/azalea_leaves"}},
			map[string]any{"when": s.State, "apply": map[string]any{"model": empty}},
		}})
		return i
	}
	return -1
}
