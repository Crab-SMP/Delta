package javapack

import (
	"image"
	"path"
	"strconv"
	"strings"
)

// The pictures of live particle effects (particles/live.go): an item model per tile of the texture, a flat square that
// takes the colour of the item's custom model data. The first float of that is the tile's number.

const mostTiles = 128

// commonSheets are textures too many effects share for one that needs to be live to make the others so.
var commonSheets = map[string]bool{"textures/particle/particles": true}

func (b *builder) particleSheets() {
	live := map[string]bool{}
	for _, e := range b.res.Particles {
		if e.Live != nil && e.NeedsLive && !commonSheets[e.Live.Texture] {
			live[e.Live.Texture] = true
		}
	}
	made := map[string]string{}
	for _, id := range sortedKeys(b.res.Particles) {
		e := b.res.Particles[id]
		if e.Live == nil {
			continue
		}
		// A vanilla effect has its Java particle.
		if strings.HasPrefix(id, "minecraft:") || !e.NeedsLive && !live[e.Live.Texture] {
			e.Live, e.NeedsLive = nil, false
			continue
		}
		e.Note, e.NeedsLive = "", true
		cols, rows, ok := e.Live.Tiles()
		if !ok || cols*rows > mostTiles {
			continue
		}
		tex, ok := b.texture("item", e.Live.Texture)
		if !ok {
			continue
		}
		e.Live.Cols, e.Live.Rows = cols, rows
		key := strings.ToLower(e.Live.Texture) + "|" + strconv.Itoa(cols) + "x" + strconv.Itoa(rows)
		sheet := made[key]
		if sheet == "" {
			sheet = "particle/" + b.safeName("particle", path.Base(strings.ToLower(e.Live.Texture)))
			made[key] = sheet
			b.spriteModels(sheet, tex, image.Pt(cols, rows))
		}
		e.Live.Sheet = Namespace + ":" + sheet
	}
}

func (b *builder) spriteModels(sheet string, tex texInfo, grid image.Point) {
	entries := make([]any, 0, grid.X*grid.Y)
	for i := range grid.X * grid.Y {
		name := sheet + "/t" + strconv.Itoa(i)
		u, v := 16/float64(grid.X), 16/float64(grid.Y)
		x, y := float64(i%grid.X)*u, float64(i/grid.X)*v
		face := func(uv [4]float64) map[string]any {
			return map[string]any{"uv": uv, "texture": "#0", "tintindex": 0}
		}
		b.json("assets/"+Namespace+"/models/"+name+".json", map[string]any{
			"textures": map[string]string{"0": tex.id},
			"elements": []any{map[string]any{"from": [3]float64{0, 0, 8}, "to": [3]float64{16, 16, 8}, "shade": false, "faces": map[string]any{
				"south": face([4]float64{x, y, x + u, y + v}), "north": face([4]float64{x + u, y, x, y + v})}}},
		})
		entries = append(entries, map[string]any{"threshold": i, "model": tintedModel(Namespace + ":" + name)})
	}
	b.json("assets/"+Namespace+"/items/"+sheet+".json", map[string]any{"model": map[string]any{
		"type": "minecraft:range_dispatch", "property": "minecraft:custom_model_data", "index": 0, "entries": entries}})
}
