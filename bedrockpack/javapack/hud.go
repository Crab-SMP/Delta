package javapack

import (
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// HUD markers. A Bedrock pack with a HUD of its own (ui/hud_screen.json and the files it pulls in)
// takes its data from the title, subtitle or action bar: the server sends a title that starts
// with or holds a marker ("update:", "sb:"), the pack never shows that title and draws its own
// controls from it instead, often keeping the last one ("title preserve"). On Java such a title
// would flash on screen as text, so the bridge does not show titles that hold a marker; the ones
// whose text the pack writes on screen (a sidebar made of a title) it shows as a Java sidebar.
//
// Packs test for their markers in binding expressions, written in many ways:
//
//	(#hud_title_text_string - 'cbm:party')                     the marker as a literal
//	('%.7s' * #hud_title_text_string) = 'update:'               a prefix of the title
//	(#hud_title_text_string - $update_string)                   the marker in a variable
//	                                                            ("$update_string": "update:")
//	(#preserved_text - 'sb:')                                   a copy of the title: a binding
//	                                                            with binding_name_override, or a
//	                                                            view binding from the title
//
// So a ui file's names for the HUD strings are the strings themselves and every name a binding
// gives them in that file (followed to names of names); the markers are the literals and the
// variables' values in any expression of that file that reads one of those names.
//
// A marker is a panel marker when the pack writes the text it cut the marker from: a view
// binding whose source is the title minus the marker, not compared to anything, and whose target
// is not a switch (#visible, #enabled, #alpha).

var (
	hudStrings = []string{"#hud_title_text_string", "#hud_subtitle_text_string", "#hud_actionbar_text_string"}
	jsonObject = regexp.MustCompile(`\{[^{}]*\}`)
	jsonString = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)
	uiVariable = regexp.MustCompile(`"(\$[\w.]+)(?:\|default)?"\s*:\s*"((?:[^"\\]|\\.)*)"`)
	// A text an expression tests the title with: cut from it or compared to something.
	uiTested = regexp.MustCompile(`[-=]\s*(?:'([^']*)'|(\$[\w.]+))|(?:'([^']*)'|(\$[\w.]+))\s*=`)
	// The whole of an expression that is a name less a text: what a panel writes.
	uiCut       = regexp.MustCompile(`^(#[\w.]+)\s*-\s*(?:'([^']*)'|(\$[\w.]+))$`)
	bindingName = regexp.MustCompile(`"binding_name"\s*:\s*"(#[\w.]+)"`)
	bindingOver = regexp.MustCompile(`"binding_name_override"\s*:\s*"(#[\w.]+)"`)
	viewSource  = regexp.MustCompile(`"source_property_name"\s*:\s*"((?:[^"\\]|\\.)*)"`)
	viewTarget  = regexp.MustCompile(`"target_property_name"\s*:\s*"(#[\w.]+)"`)
	colourCode  = regexp.MustCompile(`§.`)
)

// switchTargets are view binding targets that switch a control rather than give it text.
var switchTargets = map[string]bool{"#visible": true, "#enabled": true, "#alpha": true, "#propagate_alpha": true}

// HudOf lists the HUD markers of the packs' ui files and, of those, the panel markers, sorted.
func HudOf(packs []*Source) (markers, panels []string) {
	vars := map[string][]string{}
	type file struct{ data []byte }
	var files []file
	for _, s := range packs {
		for name, b := range s.files {
			if !strings.HasPrefix(name, "ui/") || !strings.HasSuffix(name, ".json") {
				continue
			}
			for _, m := range uiVariable.FindAllSubmatch(b, -1) {
				vars[string(m[1])] = append(vars[string(m[1])], string(m[2]))
			}
			files = append(files, file{b})
		}
	}
	seen, shown := map[string]bool{}, map[string]bool{}
	for _, f := range files {
		names := hudNames(f.data)
		if len(names) == 0 {
			continue
		}
		reads := func(expr string) bool {
			for n := range names {
				if strings.Contains(expr, n) {
					return true
				}
			}
			return false
		}
		values := func(lit, ref string) []string {
			if ref != "" {
				return vars[ref]
			}
			return []string{lit}
		}
		for _, m := range jsonString.FindAllSubmatch(f.data, -1) {
			expr := string(m[1])
			if !reads(expr) || !strings.ContainsAny(expr, "-=*") {
				continue
			}
			// Only texts the title is tested with: a literal joined to it ('textures/x_' + ...)
			// is not a marker.
			for _, t := range uiTested.FindAllStringSubmatch(expr, -1) {
				for _, v := range append(values(t[1], t[2]), values(t[3], t[4])...) {
					if hudMarkerText(v) {
						seen[v] = true
					}
				}
			}
		}
		for _, o := range jsonObject.FindAll(f.data, -1) {
			src, tgt := viewSource.FindSubmatch(o), viewTarget.FindSubmatch(o)
			if src == nil || tgt == nil || switchTargets[string(tgt[1])] {
				continue
			}
			// The panel's text is the whole title less the marker; a control that shows a part
			// of it (fixed-width fields cut with '%.Ns') is not a panel of text.
			c := uiCut.FindStringSubmatch(strings.Trim(string(src[1]), "() "))
			if c == nil || !names[c[1]] {
				continue
			}
			for _, v := range values(c[2], c[3]) {
				if hudMarkerText(v) {
					shown[v] = true
				}
			}
		}
	}
	for m := range seen {
		markers = append(markers, m)
	}
	for m := range shown {
		if seen[m] {
			panels = append(panels, m)
		}
	}
	sort.Strings(markers)
	sort.Strings(panels)
	return markers, panels
}

// A pack can keep a text on screen after the server has sent another one ("title preserve"): a
// control reads the title under a second name only when its own visibility changes, which it
// ties to a marker, and writes what follows the marker. A screen laid out afresh has nothing
// kept, so the bridge remembers the last text with each such marker and the overlay shows what
// the HUD shows of it (hudoverlay_engine.go).

// HudKeep is a text the packs' HUD keeps: the last one of this kind (Global) with the marker.
type HudKeep struct{ Global, Marker string }

// HudKeptKey is the HudGlobals key of the last text kept for k.
func HudKeptKey(k HudKeep) string { return "kept:" + k.Global + ":" + k.Marker }

// hudKeeps are the texts the packs' HUD keeps.
func hudKeeps(packs []*Source) []HudKeep {
	vars := map[string][]string{}
	var roots []any
	for _, s := range packs {
		for _, name := range s.Files("ui/") {
			data, ok := s.File(name)
			if !ok || !strings.HasSuffix(name, ".json") {
				continue
			}
			for _, m := range uiVariable.FindAllSubmatch(data, -1) {
				vars[string(m[1])] = append(vars[string(m[1])], string(m[2]))
			}
			var root any
			if strings.Contains(string(data), "binding_condition") && json.Unmarshal(stripJSON(data), &root) == nil {
				roots = append(roots, root)
			}
		}
	}
	found := map[HudKeep]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case []any:
			keepsOf(t, vars, found)
			for _, e := range t {
				walk(e)
			}
		case map[string]any:
			for _, e := range t {
				walk(e)
			}
		}
	}
	for _, r := range roots {
		walk(r)
	}
	out := make([]HudKeep, 0, len(found))
	for k := range found {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return HudKeptKey(out[i]) < HudKeptKey(out[j]) })
	return out
}

// keepsOf adds what one list of bindings keeps: a HUD text read under another name only when
// the control's visibility changes, and the markers its view bindings test that text with.
func keepsOf(list []any, vars map[string][]string, out map[HudKeep]bool) {
	var globals []string
	for _, raw := range list {
		m, _ := raw.(map[string]any)
		name, _ := m["binding_name"].(string)
		_, renamed := m["binding_name_override"].(string)
		if m["binding_condition"] == "visibility_changed" && renamed && slices.Contains(hudStrings, name) {
			globals = append(globals, name)
		}
	}
	if len(globals) == 0 {
		return
	}
	for _, raw := range list {
		m, _ := raw.(map[string]any)
		src, _ := m["source_property_name"].(string)
		for _, t := range uiTested.FindAllStringSubmatch(src, -1) {
			values := []string{t[1], t[3]}
			values = append(append(values, vars[t[2]]...), vars[t[4]]...)
			for _, v := range values {
				if hudMarkerText(v) {
					for _, g := range globals {
						out[HudKeep{g, v}] = true
					}
				}
			}
		}
	}
}

// HudMarkersOf lists the HUD markers of the packs' ui files, sorted.
func HudMarkersOf(packs []*Source) []string {
	m, _ := HudOf(packs)
	return m
}

// hudNames are the names a ui file has for the HUD strings: the strings and what its bindings
// call them.
func hudNames(data []byte) map[string]bool {
	names := map[string]bool{}
	for _, s := range hudStrings {
		if strings.Contains(string(data), s) {
			names[s] = true
		}
	}
	if len(names) == 0 {
		return nil
	}
	objects := jsonObject.FindAll(data, -1)
	for changed := true; changed; {
		changed = false
		for _, o := range objects {
			var from, to string
			if n, over := bindingName.FindSubmatch(o), bindingOver.FindSubmatch(o); n != nil && over != nil {
				from, to = string(n[1]), string(over[1])
			} else if src, tgt := viewSource.FindSubmatch(o), viewTarget.FindSubmatch(o); src != nil && tgt != nil {
				from, to = strings.TrimSpace(string(src[1])), string(tgt[1])
			}
			if names[from] && !names[to] && !switchTargets[to] {
				names[to], changed = true, true
			}
		}
	}
	return names
}

// hudMarkerText reports whether a literal of an expression can be a marker: three bytes or
// more with a letter or digit, not a format ('%.6s') or only colour codes.
func hudMarkerText(s string) bool {
	if len(s) < 3 || strings.HasPrefix(s, "%") {
		return false
	}
	return strings.ContainsFunc(colourCode.ReplaceAllString(s, ""), func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	})
}
