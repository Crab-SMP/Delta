package javapack

import (
	"bytes"
	"encoding/json"
	"image"
	"image/draw"
	"math"
	"strings"
)

// Skin models: a player's figure whose every texel is a face of its own that takes its colour from the
// item's custom model data, so any skin can be shown without it being in the pack or signed by Mojang.
// They are entities like the packs' own ("crab:skin_wide", "crab:skin_slim", "crab:skin_head"), so the packs' animations
// play on them (emotes). Result.Skins says which texel (v*64+u of a 64x64 skin) each colour is.

const (
	SkinWide = "crab:skin_wide"
	SkinSlim = "crab:skin_slim"
	SkinHead = "crab:skin_head"

	skinPrefix  = "crab:skin_"
	skinTexture = "crab_skin_white"
)

func skinGeometry(slim bool) *geometry {
	arm, left := 4.0, 4.0
	right := -8.0
	if slim {
		arm, right = 3, -7
	}
	box := func(o, s [3]float64, u, v int) []geoCube {
		uv, _ := json.Marshal([2]int{u, v})
		return []geoCube{{Origin: o, Size: s, UV: uv}}
	}
	return &geometry{texW: 64, texH: 64, bones: []geoBone{
		{Name: "root"},
		{Name: "waist", Parent: "root", Pivot: [3]float64{0, 12, 0}},
		{Name: "body", Parent: "waist", Pivot: [3]float64{0, 24, 0}, Cubes: box([3]float64{-4, 12, -2}, [3]float64{8, 12, 4}, 16, 16)},
		{Name: "head", Parent: "body", Pivot: [3]float64{0, 24, 0}, Cubes: box([3]float64{-4, 24, -4}, [3]float64{8, 8, 8}, 0, 0)},
		{Name: "rightArm", Parent: "body", Pivot: [3]float64{-5, 22, 0}, Cubes: box([3]float64{right, 12, -2}, [3]float64{arm, 12, 4}, 40, 16)},
		{Name: "leftArm", Parent: "body", Pivot: [3]float64{5, 22, 0}, Cubes: box([3]float64{left, 12, -2}, [3]float64{arm, 12, 4}, 32, 48)},
		{Name: "rightLeg", Parent: "root", Pivot: [3]float64{-1.9, 12, 0}, Cubes: box([3]float64{-3.9, 0, -2}, [3]float64{4, 12, 4}, 0, 16)},
		{Name: "leftLeg", Parent: "root", Pivot: [3]float64{1.9, 12, 0}, Cubes: box([3]float64{-0.1, 0, -2}, [3]float64{4, 12, 4}, 16, 48)},
	}}
}

// skinRigs are the entity definitions of the skin models: every animation of the packs that moves a player's
// limbs is listed, never played by itself, so each limb becomes a part.
func (b *builder) skinRigs() (out []*entityDef) {
	limbs := []string{"rightarm", "leftarm", "rightleg", "leftleg", "head"}
	anims := map[string]string{}
	for _, s := range b.in.Packs {
		for _, n := range s.Files("animations/") {
			var f struct {
				A map[string]struct {
					Bones map[string]json.RawMessage `json:"bones"`
				} `json:"animations"`
			}
			if !strings.HasSuffix(n, ".json") || !strings.Contains(n, "emote") || !s.readJSON(n, &f) {
				continue
			}
			for id, a := range f.A {
				n := 0
				for bone := range a.Bones {
					for _, l := range limbs {
						if strings.EqualFold(bone, l) {
							n++
						}
					}
				}
				if n >= 3 && len(anims) < 200 {
					anims[id] = id
				}
			}
		}
	}
	if len(anims) == 0 {
		return nil // a pack that never moves a player needs no figures of one
	}
	white := texInfo{id: Namespace + ":item/" + skinTexture, size: image.Point{X: 64, Y: 64}}
	b.texDone["item||"+skinTexture] = white
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	draw.Draw(img, img.Bounds(), image.NewUniform(skinWhite), image.Point{}, draw.Src)
	var png bytes.Buffer
	if encodePNG(&png, img) != nil {
		return nil
	}
	b.files["assets/"+Namespace+"/textures/item/"+skinTexture+".png"] = png.Bytes()
	head := skinGeometry(false)
	head.bones = []geoBone{{Name: "root"}, {Name: "head", Parent: "root", Cubes: head.bones[3].Cubes}}
	head.bones[1].Cubes[0].Origin[1] = 0
	for id, g := range map[string]*geometry{SkinWide: skinGeometry(false), SkinSlim: skinGeometry(true), SkinHead: head} {
		g.id = "geometry." + id
		b.geos[g.id] = g
		d := &entityDef{id: id, textures: map[string]string{"default": skinTexture}, geometry: map[string]string{"default": g.id}}
		if id != SkinHead {
			d.animations = anims
			for n := range anims {
				raw, _ := json.Marshal(map[string]string{n: "0.0"})
				d.scripts.Animate = append(d.scripts.Animate, raw)
			}
		}
		out = append(out, d)
	}
	return out
}

// texelFaces makes every texel of a model's faces an element with a tint of its own. It returns the texels
// by tint index.
func texelFaces(model map[string]any) (texels []uint16) {
	list, _ := model["elements"].([]any)
	var out []any
	for _, raw := range list {
		el := raw.(map[string]any)
		from, to := el["from"].([]float64), el["to"].([]float64)
		faces := el["faces"].(map[string]any)
		for _, dir := range faceNames {
			f, ok := faces[dir].(map[string]any)
			if !ok {
				continue
			}
			uv := f["uv"].([]float64)
			nu, nv := int(math.Round(math.Abs(uv[2]-uv[0])*4)), int(math.Round(math.Abs(uv[3]-uv[1])*4))
			for j := range nv {
				for i := range nu {
					// The corner of this texel along the face's u and v (0 to 1).
					a0, a1 := float64(i)/float64(nu), float64(i+1)/float64(nu)
					b0, b1 := float64(j)/float64(nv), float64(j+1)/float64(nv)
					lo, hi := faceRect(dir, from, to, a0, a1, b0, b1)
					texels = append(texels, texelAt(uv[1], uv[3], b0, b1)*64+texelAt(uv[0], uv[2], a0, a1))
					out = append(out, map[string]any{"from": lo, "to": hi, "faces": map[string]any{
						dir: map[string]any{"uv": []float64{0, 0, 16, 16}, "texture": "#0", "tintindex": len(texels) - 1}}})
				}
			}
		}
	}
	model["elements"] = out
	return texels
}

func texelAt(from, to, a, b float64) uint16 {
	return uint16(max(0, min(63, math.Floor((from+(to-from)*(a+b)/2)*4))))
}

// faceRect is the piece of a box's face between a0..a1 of its u and b0..b1 of its v, as Java lays a
// texture on it.
func faceRect(dir string, from, to []float64, a0, a1, b0, b1 float64) (lo, hi []float64) {
	lo, hi = append([]float64(nil), from...), append([]float64(nil), to...)
	span := func(axis int, up bool, p0, p1 float64) {
		n := to[axis] - from[axis]
		if up {
			lo[axis], hi[axis] = r3(from[axis]+n*p0), r3(from[axis]+n*p1)
		} else {
			lo[axis], hi[axis] = r3(to[axis]-n*p1), r3(to[axis]-n*p0)
		}
	}
	switch dir {
	case "north":
		span(0, false, a0, a1)
		span(1, false, b0, b1)
		hi[2] = lo[2]
	case "south":
		span(0, true, a0, a1)
		span(1, false, b0, b1)
		lo[2] = hi[2]
	case "west":
		span(2, true, a0, a1)
		span(1, false, b0, b1)
		hi[0] = lo[0]
	case "east":
		span(2, false, a0, a1)
		span(1, false, b0, b1)
		lo[0] = hi[0]
	case "up":
		span(0, true, a0, a1)
		span(2, true, b0, b1)
		lo[1] = hi[1]
	case "down":
		span(0, true, a0, a1)
		span(2, false, b0, b1)
		hi[1] = lo[1]
	}
	return lo, hi
}

// skinModel writes a skin model's item, coloured by the stack.
func (b *builder) skinModel(name string, model map[string]any, key string) map[string]any {
	texels := texelFaces(model)
	if b.res.Skins == nil {
		b.res.Skins = map[string][]uint16{}
	}
	b.res.Skins[key] = texels
	b.json("assets/"+Namespace+"/models/"+name+".json", model)
	tints := make([]any, len(texels))
	for i := range tints {
		tints[i] = map[string]any{"type": "minecraft:custom_model_data", "index": i, "default": 0xffffff}
	}
	return map[string]any{"type": "minecraft:model", "model": Namespace + ":" + name, "tints": tints}
}

// insideOut reports whether a geometry's boxes all have negative sizes: Bedrock draws only their insides, which
// makes a rim around what is in them.
func insideOut(g *geometry) bool {
	n := 0
	for i := range g.bones {
		for _, c := range g.bones[i].Cubes {
			if c.Size[0] >= 0 || c.Size[1] >= 0 || c.Size[2] >= 0 {
				return false
			}
			n++
		}
	}
	return n > 0
}
