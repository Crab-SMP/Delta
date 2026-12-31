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
	Cond string // Molang; "" always
	Ent  Entity
}

type entityPick struct {
	cond string
	geo  string
	tex  string
	uv   *uvAnim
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
	for _, raw := range d.renderControllers {
		if len(out) >= maxLooks {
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
		}
		if json.Unmarshal(b.renderControllers()[name], &rc) != nil || len(rc.Textures) == 0 {
			continue
		}
		var geoRef, texRef string
		_ = json.Unmarshal(rc.Geometry, &geoRef)
		_ = json.Unmarshal(rc.Textures[0], &texRef)
		pick := entityPick{geo: fold(d.geometry, geoRef, "geometry."), tex: fold(d.textures, texRef, "texture."), uv: rc.UV}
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
			break
		}
	}
	return out
}
