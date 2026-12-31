package javapack

import (
	"bytes"
	"encoding/json"
	"image"
	"image/draw"
	"image/png"
	"math"
	"strconv"
	"strings"

	mol "github.com/ezchr/delta/bedrockpack/molang"
)

// Render controllers that show one frame of a sheet at a time (uv_anim with a scale under 1): Java
// has no such thing for a model, but it plays a texture whose frames are below each other. The frames
// the controller shows, in the order and for the time it shows them, become such a texture; a
// controller that always shows one frame gets that frame alone.

const (
	uvTicks   = 400 // how long a controller is watched, in ticks
	uvMaxLoop = 200 // the longest loop kept
)

type uvAnim struct {
	Offset [2]json.RawMessage `json:"offset"`
	Scale  [2]json.RawMessage `json:"scale"`
}

type restHost struct{}

func (restHost) Query(mol.Query, []float64) float64 { return 0 }

func molangOf(raw json.RawMessage, def float64) *mol.Expr {
	var f float64
	if len(raw) == 0 {
		return mol.Num(def)
	}
	if json.Unmarshal(raw, &f) == nil {
		return mol.Num(f)
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return mol.Num(def)
	}
	x, err := mol.Compile(s, mol.NewSymbols())
	if err != nil {
		return mol.Num(def)
	}
	return x
}

// uvTexture is the texture at Bedrock path p as the controller's uv_anim shows it, false when the
// uv_anim is not one of frames.
func (b *builder) uvTexture(p string, uv *uvAnim) (texInfo, bool) {
	if uv == nil {
		return texInfo{}, false
	}
	env := mol.NewEnv(restHost{}, 1)
	sx, sy := molangOf(uv.Scale[0], 1).Eval(env), molangOf(uv.Scale[1], 1).Eval(env)
	if !(sx > 0 && sy > 0 && sx <= 1 && sy <= 1) || sx > 0.99 && sy > 0.99 {
		return texInfo{}, false
	}
	data, tga, ok := b.findTextureIn("", p)
	if !ok {
		return texInfo{}, false
	}
	raw, size, err := toPNG(data, tga)
	if err != nil {
		return texInfo{}, false
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return texInfo{}, false
	}
	w, h := max(1, int(math.Round(float64(size.X)*sx))), max(1, int(math.Round(float64(size.Y)*sy)))
	ox, oy := molangOf(uv.Offset[0], 0), molangOf(uv.Offset[1], 0)
	at := make([]image.Point, uvTicks)
	for i := range at {
		env.LifeTime = float64(i)/20 + 1e-4
		x := int(math.Round(ox.Eval(env)*float64(size.X))) % size.X
		y := int(math.Round(oy.Eval(env)*float64(size.Y))) % size.Y
		at[i] = image.Pt(min(max(x, 0), size.X-w), min(max(y, 0), size.Y-h))
	}
	loop := uvMaxLoop
	for n := 1; n <= uvMaxLoop; n++ {
		same := true
		for i := n; i < len(at) && same; i++ {
			same = at[i] == at[i-n]
		}
		if same {
			loop = n
			break
		}
	}
	type frame struct {
		Index int `json:"index"`
		Time  int `json:"time"`
	}
	var frames []frame
	var order []image.Point
	index := map[image.Point]int{}
	for _, pt := range at[:loop] {
		n, ok := index[pt]
		if !ok {
			n = len(order)
			index[pt] = n
			order = append(order, pt)
		}
		if k := len(frames); k > 0 && frames[k-1].Index == n {
			frames[k-1].Time++
			continue
		}
		frames = append(frames, frame{n, 1})
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h*len(order)))
	for i, pt := range order {
		draw.Draw(out, image.Rect(0, i*h, w, (i+1)*h), src, src.Bounds().Min.Add(pt), draw.Src)
	}
	var buf bytes.Buffer
	if encodePNG(&buf, out) != nil {
		return texInfo{}, false
	}
	name := strings.TrimPrefix(strings.ToLower(p), "textures/") + "_uv" + strconv.Itoa(len(order))
	if len(order) == 1 {
		name += "_" + strconv.Itoa(order[0].X) + "_" + strconv.Itoa(order[0].Y)
	}
	key := "uv|" + name
	if t, ok := b.texDone[key]; ok {
		return t, true
	}
	safe := b.safeName("tex/item", name)
	file := "assets/" + Namespace + "/textures/item/" + safe + ".png"
	b.files[file] = buf.Bytes()
	if len(order) > 1 {
		b.json(file+".mcmeta", map[string]any{"animation": map[string]any{"width": w, "height": h, "frames": frames}})
	}
	t := texInfo{id: Namespace + ":item/" + safe, size: image.Pt(w, h)}
	b.texDone[key] = t
	return t, true
}
