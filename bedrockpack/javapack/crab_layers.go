package javapack

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"regexp"
	"strconv"
	"strings"

	mol "github.com/ezchr/delta/bedrockpack/molang"
)

// Entities drawn in layers: a controller for the body whose texture is picked by a property (a boss's stage), and one
// after it that draws the glowing pixels on the same boxes. Java has one texture for a model, so the layers are put on
// one, for every value of the property. Without this only the glowing pixels were drawn: a boss was a few specks.

const mostStages = 16

var (
	propertyIn = regexp.MustCompile(`(?i)\b(?:q|query)\.property\(\s*'([^']+)'\s*\)`)
	pickedFrom = regexp.MustCompile(`^(?i)(array\.\w+)\s*\[(.*)\]$`)
)

// stageHost answers one property with a number and everything else with 0.
type stageHost struct {
	name  float64
	value float64
}

func (h stageHost) Query(q mol.Query, args []float64) float64 {
	if q == mol.QProperty && len(args) > 0 && args[0] == h.name {
		return h.value
	}
	return 0
}

// litByAlpha reports whether the alpha of the entity's texture says how bright a pixel is, not how solid.
func (d *entityDef) litByAlpha() bool {
	m, _, _ := strings.Cut(d.materials["default"], ":")
	return strings.HasPrefix(m, "entity_emissive_alpha")
}

// pickTexture is the texture a reference shows while prop is value.
func pickTexture(ref, prop string, value float64, arrays map[string][]string, textures map[string]string) string {
	if t := fold(textures, ref, "texture."); t != "" {
		return t
	}
	m := pickedFrom.FindStringSubmatch(strings.TrimSpace(ref))
	if m == nil {
		return ""
	}
	var entries []string
	for k, v := range arrays {
		if strings.EqualFold(k, m[1]) {
			entries = v
		}
	}
	x, err := mol.Compile(m[2], mol.NewSymbols())
	if err != nil || len(entries) == 0 {
		return ""
	}
	n := x.Eval(mol.NewEnv(stageHost{mol.Intern(prop), value}, 1))
	if n < 0 || n >= float64(len(entries)) {
		return ""
	}
	return fold(textures, entries[int(n)], "texture.")
}

// stagedPicks are the looks of an entity whose controller number at picks its texture by one property, the last of
// them for a value not known. nil: it does not.
func (b *builder) stagedPicks(d *entityDef, at int, pick entityPick, ref string, arrays map[string][]string) []entityPick {
	props := propertyIn.FindAllStringSubmatch(ref, -1)
	if len(props) == 0 || strings.Contains(ref, "life_time") {
		return nil
	}
	prop := props[0][1]
	for _, m := range props {
		if m[1] != prop {
			return nil
		}
	}
	var out []entityPick
	for v := range mostStages {
		tex := pickTexture(ref, prop, float64(v), arrays, d.textures)
		if tex == "" {
			continue
		}
		pk := pick
		pk.tex, pk.cond = tex, "q.property('"+prop+"') == "+strconv.Itoa(v)
		pk.over = b.overlays(d, at, pk.geo, prop, float64(v))
		out = append(out, pk)
	}
	if len(out) == 0 {
		return nil
	}
	rest := out[0]
	rest.cond = ""
	return append(out, rest)
}

// overlays are the textures of the controllers after number at that always draw glowing pixels on the same geometry.
func (b *builder) overlays(d *entityDef, at int, geo, prop string, value float64) (out []string) {
	for _, raw := range d.renderControllers[at+1:] {
		name, cond, ok := namedEntry(raw)
		if !ok || cond != "" {
			continue
		}
		var rc struct {
			Geometry string            `json:"geometry"`
			Textures []string          `json:"textures"`
			Parts    []json.RawMessage `json:"part_visibility"`
			Mats     json.RawMessage   `json:"materials"`
			UV       *uvAnim           `json:"uv_anim"`
			Unlit    bool              `json:"ignore_lighting"`
			Arrays   struct {
				Textures map[string][]string `json:"textures"`
			} `json:"arrays"`
		}
		if json.Unmarshal(b.renderControllers()[name], &rc) != nil || len(rc.Textures) == 0 || len(rc.Parts) > 0 || rc.UV != nil || !rc.Unlit ||
			fold(d.geometry, rc.Geometry, "geometry.") != geo {
			continue
		}
		if t := pickTexture(rc.Textures[0], prop, value, rc.Arrays.Textures, d.textures); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func (b *builder) picture(p string) (image.Image, bool) {
	data, tga, ok := b.findTextureIn("", p)
	if !ok {
		return nil, false
	}
	raw, _, err := toPNG(data, tga)
	if err != nil {
		return nil, false
	}
	img, err := png.Decode(bytes.NewReader(raw))
	return img, err == nil
}

// layeredTexture is the texture at p with others over it. solid: a pixel that is there at all is wholly there.
func (b *builder) layeredTexture(p string, over []string, solid bool) (texInfo, bool) {
	if len(over) == 0 && !solid {
		return b.texture("item", p)
	}
	name := strings.TrimPrefix(strings.ToLower(p), "textures/")
	for _, o := range over {
		name += "_" + o[strings.LastIndexByte(o, '/')+1:]
	}
	if solid {
		name += "_solid"
	}
	if t, ok := b.texDone["layers|"+name]; ok {
		return t, true
	}
	base, ok := b.picture(p)
	if !ok {
		return b.texture("item", p)
	}
	size := base.Bounds().Size()
	out, changed := image.NewNRGBA(image.Rect(0, 0, size.X, size.Y)), false
	lay := func(img image.Image, over bool) {
		at := img.Bounds().Min
		for y := range size.Y {
			for x := range size.X {
				c := color.NRGBAModel.Convert(img.At(at.X+x, at.Y+y)).(color.NRGBA)
				if over && c.A == 0 {
					continue
				}
				if (over || solid) && c.A != 0 && c.A != 255 {
					c.A, changed = 255, true
				}
				changed = changed || over
				out.SetNRGBA(x, y, c)
			}
		}
	}
	lay(base, false)
	for _, o := range over {
		if img, ok := b.picture(o); ok && img.Bounds().Size() == size {
			lay(img, true)
		}
	}
	if !changed {
		return b.texture("item", p)
	}
	var buf bytes.Buffer
	if encodePNG(&buf, out) != nil {
		return texInfo{}, false
	}
	safe := b.safeName("tex/item", name)
	b.files["assets/"+Namespace+"/textures/item/"+safe+".png"] = buf.Bytes()
	t := texInfo{id: Namespace + ":item/" + safe, size: size}
	b.texDone["layers|"+name] = t
	return t, true
}
