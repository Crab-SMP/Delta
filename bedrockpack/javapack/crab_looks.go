package javapack

import (
	"encoding/json"
	"strings"
)

// Looks: an entity file that lists render controllers with conditions shows one or another of its
// geometries and textures by the entity's properties (a glow in nine colours and three sizes). Each
// controller that names its geometry and texture outright becomes a look with its condition; the
// bridge picks the first whose condition holds.

// Look is one of an entity's looks.
type Look struct {
	// Bright: drawn without the world's light.
	Bright bool
	// Inside: only the insides of its boxes are drawn (crab_skin.go).
	Inside bool
	Cond   string // Molang; "" always
	Ent    Entity
}

type entityPick struct {
	cond string
	geo  string
	tex  string
	uv   *uvAnim
	// frames are the textures shown in turn (crab_worn.go); bright: not lit by the world.
	frames []string
	bright bool
	over   []string // textures drawn on the same boxes over tex (crab_layers.go)
}

const maxLooks = 64

func fold(m map[string]string, ref, prefix string) string {
	key, ok := cutPrefixFold(strings.TrimSpace(ref), prefix)
	if !ok {
		return ""
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v
		}
	}
	return ""
}

// entityPicks are the looks the entity's controllers give it, up to the first that is always shown.
func (b *builder) entityPicks(d *entityDef) (out []entityPick) {
	worn := strings.HasPrefix(d.id, wornPrefix)
	most := maxLooks
	if worn {
		most = maxWornLooks
	}
	for i, raw := range d.renderControllers {
		if len(out) >= most {
			break
		}
		name, cond, ok := namedEntry(raw)
		if !ok {
			continue
		}
		var rc struct {
			Geometry json.RawMessage   `json:"geometry"`
			Textures []json.RawMessage `json:"textures"`
			Parts    []json.RawMessage `json:"part_visibility"`
			UV       *uvAnim           `json:"uv_anim"`
			Unlit    bool              `json:"ignore_lighting"`
			Mats     json.RawMessage   `json:"materials"`
			Arrays   struct {
				Textures map[string][]string `json:"textures"`
			} `json:"arrays"`
		}
		if json.Unmarshal(b.renderControllers()[name], &rc) != nil || len(rc.Textures) == 0 {
			continue
		}
		var geoRef, texRef string
		_ = json.Unmarshal(rc.Geometry, &geoRef)
		_ = json.Unmarshal(rc.Textures[0], &texRef)
		pick := entityPick{geo: fold(d.geometry, geoRef, "geometry."), tex: fold(d.textures, texRef, "texture."), uv: rc.UV}
		pick.bright = rc.Unlit || strings.Contains(string(rc.Mats), "missive")
		if pick.tex == "" {
			if pick.frames = arrayFrames(strings.TrimSpace(texRef), rc.Arrays.Textures, d.textures); len(pick.frames) > 0 {
				pick.tex = pick.frames[0]
			}
		}
		if pick.geo != "" && pick.tex == "" && cond == "" && len(rc.Parts) == 0 && !worn {
			if staged := b.stagedPicks(d, i, pick, texRef, rc.Arrays.Textures); staged != nil {
				return append(out, staged...)
			}
		}
		if pick.geo == "" || pick.tex == "" {
			if cond == "" && len(rc.Parts) == 0 {
				break // the entity's own look, picked in a way not read here
			}
			continue
		}
		var conds []string
		if cond != "" {
			conds = append(conds, "("+cond+")")
		}
		if len(rc.Parts) == 1 {
			if part, c, ok := namedEntry(rc.Parts[0]); ok && part == "*" && c != "" && c != "true" {
				conds = append(conds, "("+c+")")
			}
		}
		pick.cond = strings.Join(conds, " && ")
		out = append(out, pick)
		if pick.cond == "" {
			if !worn && !pick.bright && pick.uv == nil && pick.frames == nil {
				out[len(out)-1].over = b.overlays(d, i, pick.geo, "", 0)
			}
			break
		}
	}
	return out
}
