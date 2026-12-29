package bdsphys

import (
	"strings"

	"delta/core/internal/blocks"
)

var kinds = map[string]Kind{
	"ladder": KindLadder, "vine": KindVine, "cave_vines": KindVine, "cave_vines_body_with_berries": KindVine,
	"cave_vines_head_with_berries": KindVine, "twisting_vines": KindVine, "weeping_vines": KindVine,
	"scaffolding": KindScaffolding, "powder_snow": KindPowderSnow, "web": KindWeb, "sweet_berry_bush": KindBerryBush,
	"honey_block": KindHoney, "slime": KindSlime, "bed": KindBed, "soul_sand": KindSoulSand,
}

var frictions = map[string]float32{"ice": 0.98, "packed_ice": 0.98, "frosted_ice": 0.98, "blue_ice": 0.989, "slime": 0.8, "honey_block": 0.8}

// FromPalette gives what the movement needs of a block of the palette. known is false when its boxes are
// not known; they are taken as none then.
func FromPalette(p *blocks.Palette, i uint32) (b Block, known bool) {
	if p.IsAir(i) {
		return Block{Air: true}, true
	}
	name := strings.TrimPrefix(p.Name(i), "minecraft:")
	props := p.States[i].Properties
	b.Kind, b.Friction = kinds[name], frictions[name]
	if v, ok := props["growth"].(int32); ok && v == 0 && b.Kind == KindBerryBush {
		b.Kind = 0 // a sapling does not hold anyone
	}
	if name == "bubble_column" {
		b.Kind, b.Liquid = KindBubbleUp, LiquidWater
		if v, _ := props["drag_down"].(uint8); v != 0 {
			b.Kind = KindBubbleDown
		}
	}
	switch name {
	case "water", "flowing_water":
		b.Liquid = LiquidWater
	case "lava", "flowing_lava":
		b.Liquid = LiquidLava
	}
	if v, ok := props["liquid_depth"].(int32); ok {
		b.Depth = uint8(v)
	}
	if v, ok := props["stability"].(int32); ok {
		b.ScaffoldStability = uint8(v)
	}
	if v, ok := props["weirdo_direction"].(int32); ok {
		b.Stair, b.Closed = true, uint8(v)+1
	}
	b.Solid = p.Solid(i)
	bds, _, known := p.Boxes(i)
	for _, o := range bds {
		var f Box
		for k := range o {
			f[k] = float32(o[k])
		}
		b.Boxes = append(b.Boxes, f)
	}
	return b, known || b.Kind == KindScaffolding || b.Kind == KindPowderSnow
}
