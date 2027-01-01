package javapack

// A render controller's uv_anim shows a part of an entity's texture, often one frame of a strip of
// frames picked by the time, and ignore_lighting draws it full bright. Without the first a model
// wore the whole strip at once: wrong colours and shapes. The part (or the frames, as a Java
// animated texture) is cut out here, so the model's UVs stay as they are.

import (
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"

	mol "github.com/ezchr/delta/bedrockpack/molang"
)

const (
	// uvSamples is how many ticks of life_time are looked at for the frames and their cycle.
	uvSamples = 400
	uvPeriod  = 200 // the longest cycle kept
	// uvMaxFrames and uvMaxHeight bound an animated texture made here.
	uvMaxFrames = 64
	uvMaxHeight = 8192
)

// uvLook is how a render controller shows an entity's texture.
type uvLook struct {
	offset, scale [2]*mol.Expr // nil offset and scale: the whole texture
	fullBright    bool
}

// stillHost answers every query with 0: a model at rest.
type stillHost struct{}

func (stillHost) Query(mol.Query, []float64) float64 { return 0 }

// uvLookOf reads it from the entity's first render controller, the one its texture comes from.
func (b *builder) uvLookOf(d *entityDef) uvLook {
	if len(d.renderControllers) == 0 {
		return uvLook{}
	}
	name, _, ok := namedEntry(d.renderControllers[0])
	if !ok {
		return uvLook{}
	}
	return b.uvLookNamed(name)
}

// uvLookNamed is how the render controller called name shows its texture.
func (b *builder) uvLookNamed(name string) (l uvLook) {
	var rc struct {
		UV struct {
			Offset []json.RawMessage `json:"offset"`
			Scale  []json.RawMessage `json:"scale"`
		} `json:"uv_anim"`
		Unlit json.RawMessage `json:"ignore_lighting"`
	}
	raw, found := b.renderControllers()[name]
	if !found || json.Unmarshal(raw, &rc) != nil {
		return l
	}
	l.fullBright = strings.Trim(string(rc.Unlit), `"`) == "true"
	if len(rc.UV.Offset) != 2 || len(rc.UV.Scale) != 2 {
		return l
	}
	syms := mol.NewSymbols()
	expr := func(raw json.RawMessage) *mol.Expr {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			s = string(raw)
		}
		x, err := mol.Compile(s, syms)
		if err != nil || !x.Known() {
			return nil
		}
		return x
	}
	off := [2]*mol.Expr{expr(rc.UV.Offset[0]), expr(rc.UV.Offset[1])}
	scale := [2]*mol.Expr{expr(rc.UV.Scale[0]), expr(rc.UV.Scale[1])}
	if off[0] != nil && off[1] != nil && scale[0] != nil && scale[1] != nil {
		l.offset, l.scale = off, scale
	}
	return l
}

// uvFrames are the parts of a w by h texture that l shows, one a tick, over one cycle.
func uvFrames(l uvLook, w, h int) []image.Rectangle {
	env := mol.NewEnv(stillHost{}, 1)
	all := make([]image.Rectangle, uvSamples)
	var size image.Point
	for i := range all {
		env.LifeTime = float64(i) / 20
		if i == 0 {
			size.X = clampInt(int(l.scale[0].Eval(env)*float64(w)+0.5), 1, w)
			size.Y = clampInt(int(l.scale[1].Eval(env)*float64(h)+0.5), 1, h)
		}
		x := wrapInt(int(l.offset[0].Eval(env)*float64(w)+0.5), w)
		y := wrapInt(int(l.offset[1].Eval(env)*float64(h)+0.5), h)
		all[i] = image.Rectangle{image.Point{x, y}, image.Point{x + size.X, y + size.Y}}
	}
	if !slices.ContainsFunc(all, func(r image.Rectangle) bool { return r != all[0] }) {
		return all[:1]
	}
	for p := 1; p <= uvPeriod; p++ {
		if slices.Equal(all[:uvSamples-p], all[p:]) {
			return all[:p]
		}
	}
	return all[:uvPeriod]
}

func clampInt(v, lo, hi int) int { return max(lo, min(v, hi)) }

func wrapInt(v, n int) int { return ((v % n) + n) % n }

func sum16(s string) []byte {
	sum := sha1.Sum([]byte(s))
	return sum[:4]
}

// uvTexture is the texture t as l shows it: cut out, or animated. t itself when l shows all of it
// or it cannot be done.
func (b *builder) uvTexture(t texInfo, l uvLook) texInfo {
	ns, p, _ := strings.Cut(t.id, ":")
	if l.offset[0] == nil || ns != Namespace {
		return t
	}
	file := "assets/" + ns + "/textures/" + p
	if _, animated := b.files[file+".png.mcmeta"]; animated {
		return t
	}
	src, err := png.Decode(bytes.NewReader(b.files[file+".png"]))
	if err != nil {
		return t
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	ticks := uvFrames(l, w, h)
	size := ticks[0].Size()
	if len(ticks) == 1 && ticks[0] == image.Rect(0, 0, w, h) {
		return t
	}
	// Keep every step'th tick until the frames fit one picture.
	var frames []image.Rectangle
	var order []map[string]any
	limit := min(uvMaxFrames, uvMaxHeight/size.Y)
	if limit < 1 {
		return t
	}
	for step := 1; ; step++ {
		frames, order = frames[:0], order[:0]
		last := -1
		for i := 0; i < len(ticks); i += step {
			n := slices.Index(frames, ticks[i])
			if n < 0 {
				n = len(frames)
				frames = append(frames, ticks[i])
			}
			time := min(step, len(ticks)-i)
			if n == last {
				order[len(order)-1]["time"] = order[len(order)-1]["time"].(int) + time
				continue
			}
			order, last = append(order, map[string]any{"index": n, "time": time}), n
		}
		if len(frames) <= limit {
			break
		}
	}
	name := fmt.Sprintf("%s_uv%x", p, sum16(fmt.Sprint(ticks)))
	if _, done := b.files["assets/"+ns+"/textures/"+name+".png"]; !done {
		out := image.NewNRGBA(image.Rect(0, 0, size.X, size.Y*len(frames)))
		for n, r := range frames {
			for y := range size.Y {
				for x := range size.X {
					c := color.NRGBAModel.Convert(src.At(src.Bounds().Min.X+(r.Min.X+x)%w, src.Bounds().Min.Y+(r.Min.Y+y)%h))
					out.SetNRGBA(x, n*size.Y+y, c.(color.NRGBA))
				}
			}
		}
		var buf bytes.Buffer
		if encodePNG(&buf, out) != nil {
			return t
		}
		b.files["assets/"+ns+"/textures/"+name+".png"] = buf.Bytes()
		if len(frames) > 1 {
			meta, _ := json.Marshal(map[string]any{"animation": map[string]any{"width": size.X, "height": size.Y, "frames": order}})
			b.files["assets/"+ns+"/textures/"+name+".png.mcmeta"] = meta
		}
	}
	return texInfo{id: ns + ":" + name, size: size}
}
