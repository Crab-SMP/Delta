package javapack

// Bedrock draws an entity once for each of its render controllers whose condition holds, each with
// a geometry and texture of its own: glows and shells over a mob, and (a pack's player entity)
// cosmetics chosen by the player's properties. The first controller of a custom entity is the
// entity itself; each further one is a Layer, a model the bridge shows while its condition holds.
// A pack's player entity adds its layers to every player.

import (
	"bytes"
	"encoding/json"
	"image/png"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Layer is a model drawn over an entity while When, a Molang condition on it ("": always), holds.
type Layer struct {
	When   string
	Entity Entity
}

// maxLayers bounds the layers of one entity.
const maxLayers = 512

// playerRenderPrefix starts the names of the game's own player render controllers, which draw the
// player the Java client already draws.
const playerRenderPrefix = "controller.render.player."

type layerOut struct {
	o     *entityOut
	owner string // entity id
	when  string
}

// vanillaLayerGeos are the game's own geometries a layer may use: the cape (a plate behind the
// body, turned so its picture faces out).
var vanillaLayerGeos = sync.OnceValue(func() map[string]*geometry {
	out := map[string]*geometry{}
	parseGeometries([]byte(`{"format_version":"1.12.0","minecraft:geometry":[{"description":{"identifier":"geometry.cape","texture_width":64,"texture_height":32},
		"bones":[{"name":"body","pivot":[0,24,0]},{"name":"cape","parent":"body","pivot":[0,24,0],"rotation":[0,180,0],
		"cubes":[{"origin":[-5,8,-3],"size":[10,16,1],"uv":[0,0]}]}]}]}`), out)
	return out
})

// rcDef is what a layer needs of a render controller.
type rcDef struct {
	Geometry  string                       `json:"geometry"`
	Textures  []string                     `json:"textures"`
	Materials []map[string]string          `json:"materials"`
	Parts     []map[string]json.RawMessage `json:"part_visibility"`
	Arrays    struct {
		Textures   map[string][]string `json:"textures"`
		Geometries map[string][]string `json:"geometries"`
	} `json:"arrays"`
}

// layersOf are the layers of entity d, their models not yet built.
func (b *builder) layersOf(d *entityDef) (out []*layerOut) {
	player := d.id == "minecraft:player"
	seen := map[string]bool{}
	for i, raw := range d.renderControllers {
		if len(out) >= maxLayers {
			break
		}
		name, when, ok := namedEntry(raw)
		if !ok || !player && i == 0 {
			continue
		}
		if player && strings.HasPrefix(strings.ToLower(name), playerRenderPrefix) {
			continue
		}
		var rc rcDef
		data, found := b.renderControllers()[name]
		if !found || json.Unmarshal(data, &rc) != nil || len(rc.Textures) == 0 || b.special(d, &rc) {
			continue
		}
		geoID := lookupRef(d.geometry, "geometry.", first(rc.Geometry, rc.Arrays.Geometries))
		texPath := lookupRef(d.textures, "texture.", first(rc.Textures[0], rc.Arrays.Textures))
		g := b.geos[geoID]
		if g == nil {
			g = vanillaLayerGeos()[strings.ToLower(geoID)]
		}
		if g == nil || texPath == "" {
			continue
		}
		g = visibleBones(g, rc.Parts)
		tex, ok := b.texture("item", texPath)
		if !ok || b.transparent(tex) {
			continue
		}
		uv := b.uvLookNamed(name)
		key := geoID + "|" + tex.id + "|" + when + "|" + strconv.Itoa(len(g.bones))
		if seen[key] {
			continue
		}
		seen[key] = true
		o := &entityOut{def: d, geo: g, tex: b.uvTexture(tex, uv), uv: uv, layer: true}
		out = append(out, &layerOut{o: o, owner: d.id, when: when})
	}
	return out
}

// special reports a controller drawn with a material whose effect Java cannot have: an outline
// (a shell seen from inside), a mask or the enchantment glint.
func (b *builder) special(d *entityDef, rc *rcDef) bool {
	for _, m := range rc.Materials {
		for _, ref := range m {
			name := strings.ToLower(ref + " " + lookupRef(d.materials, "material.", ref))
			for _, s := range []string{"outline", "mask", "glint", "enchant"} {
				if strings.Contains(name, s) {
					return true
				}
			}
		}
	}
	return false
}

// first is ref, or the first entry of the array it indexes ("Array.x[...]").
func first(ref string, arrays map[string][]string) string {
	ref = strings.TrimSpace(ref)
	i := strings.IndexByte(ref, '[')
	if i <= 0 {
		return ref
	}
	for name, entries := range arrays {
		if len(entries) > 0 && strings.EqualFold(name, strings.TrimSpace(ref[:i])) {
			return entries[0]
		}
	}
	return ""
}

// lookupRef is the value of "<prefix><key>" in the entity's own table ("" if none).
func lookupRef(table map[string]string, prefix, ref string) string {
	key, ok := cutPrefixFold(strings.TrimSpace(ref), prefix)
	if !ok {
		return ""
	}
	for k, v := range table {
		if strings.EqualFold(k, key) {
			return v
		}
	}
	return ""
}

// visibleBones is g without the cubes of the bones the controller's part_visibility turns off
// for good (a condition that may change is left on).
func visibleBones(g *geometry, parts []map[string]json.RawMessage) *geometry {
	if len(parts) == 0 {
		return g
	}
	out := *g
	out.bones = slices.Clone(g.bones)
	for i := range out.bones {
		name := strings.ToLower(out.bones[i].Name)
		shown := true
		for _, p := range parts { // later entries win
			for pattern, v := range p {
				if wildcard(strings.ToLower(pattern), name) {
					shown = !slices.Contains([]string{"false", "0", "0.0"}, strings.Trim(string(v), `" `))
				}
			}
		}
		if !shown {
			out.bones[i].Cubes = nil
		}
	}
	return &out
}

// wildcard matches name against a pattern where "*" is any run of characters.
func wildcard(pattern, name string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == name
	}
	if !strings.HasPrefix(name, parts[0]) {
		return false
	}
	name = name[len(parts[0]):]
	for _, p := range parts[1 : len(parts)-1] {
		i := strings.Index(name, p)
		if i < 0 {
			return false
		}
		name = name[i+len(p):]
	}
	return strings.HasSuffix(name, parts[len(parts)-1])
}

// transparent reports a texture with nothing to see.
func (b *builder) transparent(t texInfo) bool {
	ns, p, _ := strings.Cut(t.id, ":")
	img, err := png.Decode(bytes.NewReader(b.files["assets/"+ns+"/textures/"+p+".png"]))
	if err != nil {
		return false
	}
	r := img.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
				return false
			}
		}
	}
	return true
}
