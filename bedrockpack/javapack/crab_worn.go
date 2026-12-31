package javapack

import (
	"bytes"
	"encoding/json"
	"image"
	"image/draw"
	"image/png"
	"slices"
	"strconv"
	"strings"

	mol "github.com/ezchr/delta/bedrockpack/molang"
)

// Worn models: an attachable that draws one of many geometries by its wearer's properties (a cosmetics
// rig) cannot be Java equipment. Each of its controllers becomes a look (crab_looks.go), and the bridge
// shows the ones that hold as displays riding the wearer (Result.Worn).

const (
	wornPrefix   = "worn:"
	wornFewest   = 8 // an attachable with fewer conditional controllers is an ordinary one
	maxWornLooks = 256
)

// wornRigs are the packs' attachables of that kind as entity definitions.
func (b *builder) wornRigs() (out []*entityDef) {
	for _, s := range b.in.Packs {
		for _, n := range s.Files("attachables/") {
			var f struct {
				A struct {
					D struct {
						Identifier string            `json:"identifier"`
						Textures   map[string]string `json:"textures"`
						Geometry   map[string]string `json:"geometry"`
						Animations map[string]string `json:"animations"`
						Scripts    json.RawMessage   `json:"scripts"`
						RC         []json.RawMessage `json:"render_controllers"`
					} `json:"description"`
				} `json:"minecraft:attachable"`
			}
			if !strings.HasSuffix(n, ".json") || !s.readJSON(n, &f) || len(f.A.D.RC) < wornFewest {
				continue
			}
			d := f.A.D
			def := &entityDef{id: wornPrefix + d.Identifier, textures: d.Textures, geometry: d.Geometry, animations: d.Animations, renderControllers: d.RC}
			if len(d.Scripts) > 0 {
				_ = json.Unmarshal(d.Scripts, &def.scripts)
			}
			out = append(out, def)
		}
	}
	return out
}

// arrayFrames are the textures a controller shows one after the other ("Array.x[an expression of the
// time]"), a tick each, nil when its texture is something else.
func arrayFrames(ref string, arrays map[string][]string, textures map[string]string) []string {
	i := strings.IndexByte(ref, '[')
	if i <= 0 || !strings.HasSuffix(ref, "]") || !strings.Contains(ref, "life_time") {
		return nil
	}
	var entries []string
	for k, v := range arrays {
		if strings.EqualFold(k, strings.TrimSpace(ref[:i])) {
			entries = v
		}
	}
	x, err := mol.Compile(ref[i+1:len(ref)-1], mol.NewSymbols())
	if err != nil || len(entries) == 0 {
		return nil
	}
	env := mol.NewEnv(restHost{}, 1)
	var out []string
	for t := range uvMaxLoop {
		env.LifeTime = float64(t)/20 + 1e-4
		n := int(x.Eval(env)) % len(entries)
		p := fold(textures, entries[max(n, 0)], "texture.")
		if p == "" {
			return nil
		}
		out = append(out, p)
	}
	for n := 1; n < len(out); n++ {
		if slices.Equal(out[n:], out[:len(out)-n]) {
			return out[:n]
		}
	}
	return out
}

// framesTexture is a texture that shows the given ones in turn.
func (b *builder) framesTexture(paths []string) (texInfo, bool) {
	name := strings.TrimPrefix(strings.ToLower(paths[0]), "textures/") + "_x" + strconv.Itoa(len(paths))
	if t, ok := b.texDone["frames|"+name]; ok {
		return t, true
	}
	type frame struct {
		Index int `json:"index"`
		Time  int `json:"time"`
	}
	index := map[string]int{}
	var frames []frame
	var pics []image.Image
	var size image.Point
	for _, p := range paths {
		n, ok := index[p]
		if !ok {
			data, tga, found := b.findTextureIn("", p)
			if !found {
				return texInfo{}, false
			}
			raw, sz, err := toPNG(data, tga)
			if err != nil || len(pics) > 0 && sz != size {
				return texInfo{}, false
			}
			img, err := png.Decode(bytes.NewReader(raw))
			if err != nil {
				return texInfo{}, false
			}
			size, n = sz, len(pics)
			index[p] = n
			pics = append(pics, img)
		}
		if k := len(frames); k > 0 && frames[k-1].Index == n {
			frames[k-1].Time++
			continue
		}
		frames = append(frames, frame{n, 1})
	}
	out := image.NewNRGBA(image.Rect(0, 0, size.X, size.Y*len(pics)))
	for i, img := range pics {
		draw.Draw(out, image.Rect(0, i*size.Y, size.X, (i+1)*size.Y), img, img.Bounds().Min, draw.Src)
	}
	var buf bytes.Buffer
	if encodePNG(&buf, out) != nil {
		return texInfo{}, false
	}
	safe := b.safeName("tex/item", name)
	file := "assets/" + Namespace + "/textures/item/" + safe + ".png"
	b.files[file] = buf.Bytes()
	if len(pics) > 1 {
		b.json(file+".mcmeta", map[string]any{"animation": map[string]any{"width": size.X, "height": size.Y, "frames": frames}})
	}
	t := texInfo{id: Namespace + ":item/" + safe, size: size}
	b.texDone["frames|"+name] = t
	return t, true
}
