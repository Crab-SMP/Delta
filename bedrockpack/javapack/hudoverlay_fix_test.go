package javapack

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// hudTestConvert converts a made-up pack over a made-up game pack: hud is the pack's definitions
// (without the namespace), add the controls it puts on the HUD; files are more files of the two
// ("game/..." or "pack/..."). It runs on the layout helper when DELTA_JSONUI_HELPER names one,
// else on the Go engine.
func hudTestConvert(t *testing.T, hud string, add []string, files map[string]any) *Result {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, data []byte) {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("game/ui/_ui_defs.json", []byte(`{"ui_defs":["ui/hud_screen.json"]}`))
	write("game/ui/hud_screen.json", []byte(`{"namespace":"hud","hud_screen":{"type":"screen","controls":[{"root_panel@hud.root_panel":{}}]},"root_panel":{"type":"panel","controls":[]}}`))
	var list []string
	for _, n := range add {
		list = append(list, `{"`+n+`@hud.`+n+`":{}}`)
	}
	write("pack/ui/hud_screen.json", []byte(`{"namespace":"hud",`+hud+`,
		"root_panel":{"modifications":[{"array_name":"controls","operation":"insert_back","value":[`+strings.Join(list, ",")+`]}]}}`))
	write("pack/manifest.json", []byte(`{}`))
	for name, v := range files {
		switch v := v.(type) {
		case string:
			write(name, []byte(v))
		case image.Image:
			writePNG(t, filepath.Join(dir, name), v)
		}
	}
	game, err := ReadDir(filepath.Join(dir, "game"))
	if err != nil {
		t.Fatal(err)
	}
	pack, err := ReadDir(filepath.Join(dir, "pack"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Convert(&Input{Packs: []*Source{pack}, GameUI: game, DrawScreens: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.HudOverlay == nil {
		t.Fatalf("no overlay: %v", res.Stats.Missing)
	}
	return res
}

// solidPic is a w x h picture of one colour.
func solidPic(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{c}, image.Point{}, draw.Src)
	return img
}

// hudImagePieces are the overlay's picture pieces with these globals.
func hudImagePieces(o *HudOverlay, g HudGlobals) []HudPiece {
	var out []HudPiece
	for _, p := range o.Pieces(g, "") {
		if p.Font != HudSpaceFont && strings.Contains(p.Font, ":hud/") && !strings.Contains(p.Font, "_") {
			out = append(out, p)
		}
	}
	return out
}

// A picture of the game's UI pack a pack's control names is drawn, tinted by the control's
// colour, at its alpha times its parents'.
func TestHudOverlayGamePictureColour(t *testing.T) {
	res := hudTestConvert(t, `
	 "box":{"type":"panel","size":[40,20],"alpha":0.5,"propagate_alpha":true,"controls":[
	  {"back":{"type":"image","texture":"textures/ui/Black","size":[40,20],"color":[1,0,0]}}]}`,
		[]string{"box"}, map[string]any{"game/textures/ui/Black.png": solidPic(2, 2, color.NRGBA{255, 255, 255, 255})})
	ov := res.HudOverlay
	if len(ov.Elems) != 1 {
		t.Fatalf("elements %d: %v", len(ov.Elems), ov.Report)
	}
	p := hudImagePieces(ov, HudGlobals{})
	if len(p) != 1 || p[0].Color != "#FF0000" {
		t.Errorf("pieces %+v", p)
	}
	files := unzipAll(t, res.Zip)
	if s := string(files["assets/minecraft/shaders/core/text.vsh"]); !strings.Contains(s, "alpha = 0.5;") {
		t.Error("the parent's alpha is not the picture's")
	}
}

// glyphPlaces walks text in a picture element's font as the client does: the place of every
// picture glyph, by its character, and where the text ends.
func glyphPlaces(t *testing.T, files map[string][]byte, font, text string) (map[rune]int, int) {
	t.Helper()
	ns, name, _ := strings.Cut(font, ":")
	var f struct {
		Providers []struct {
			Type, File     string
			Height         int
			Advances       map[string]int
			Chars          []string
		}
	}
	if err := json.Unmarshal(files["assets/"+ns+"/font/"+name+".json"], &f); err != nil {
		t.Fatal(font, err)
	}
	spaces, adv := map[rune]int{}, map[rune]int{}
	for _, p := range f.Providers {
		for s, a := range p.Advances {
			spaces[[]rune(s)[0]] = a
		}
		if p.Type != "bitmap" {
			continue
		}
		_, path, _ := strings.Cut(p.File, ":")
		m, err := png.Decode(bytes.NewReader(files["assets/"+ns+"/textures/"+path]))
		if err != nil {
			t.Fatal(p.File, err)
		}
		img := toNRGBA(m)
		cols := len([]rune(p.Chars[0]))
		cw, ch := img.Bounds().Dx()/cols, img.Bounds().Dy()/len(p.Chars)
		for y, row := range p.Chars {
			for x, r := range []rune(row) {
				if r != 0 {
					ink := inkWidth(img, image.Rect(x*cw, y*ch, (x+1)*cw, (y+1)*ch))
					adv[r] = int(0.5+float32(ink)*(float32(p.Height)/float32(ch))) + 1
				}
			}
		}
	}
	at, x := map[rune]int{}, 0
	for _, r := range text {
		if a, ok := spaces[r]; ok {
			x += a
		} else if a, ok := adv[r]; ok {
			at[r], x = x, x+a
		} else {
			t.Fatalf("%U has no glyph in %s", r, font)
		}
	}
	return at, x
}

// A picture clipped by a fixed clip_ratio keeps the part its direction leaves, and one whose
// ratio the title gives is cut when the line is sent.
func TestHudOverlayClip(t *testing.T) {
	bar := func(dir string) string {
		return `"bar_` + dir + `":{"type":"image","texture":"textures/bar","size":[20,4],"clip_direction":"` + dir + `",
		 "bindings":[{"binding_name":"#hud_title_text_string"},{"binding_type":"view","source_property_name":"(#hud_title_text_string - 'hp:')","target_property_name":"#clip_ratio"}]}`
	}
	res := hudTestConvert(t, bar("left")+","+bar("right")+","+bar("up")+`,
	 "fixed":{"type":"image","texture":"textures/bar","size":[40,4],"clip_ratio":0.25,"clip_direction":"left"}`,
		[]string{"bar_left", "bar_right", "bar_up", "fixed"},
		map[string]any{"pack/textures/bar.png": solidPic(10, 4, color.NRGBA{255, 0, 0, 255})})
	ov := res.HudOverlay
	files := unzipAll(t, res.Zip)
	clips := map[string]*HudElem{}
	for i := range ov.Elems {
		e := &ov.Elems[i]
		if e.Clip != nil {
			clips[e.Name] = e
			continue
		}
		data := files["assets/delta/textures/"+e.Tex+".png"]
		c, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || e.Name != "fixed" || c.Width != 8 {
			t.Errorf("fixed clip: %s %d wide, want the 8 of 10 columns that stay", e.Name, c.Width)
		}
	}
	if len(clips) != 3 {
		t.Fatalf("bound clips %d: %v", len(clips), ov.Report)
	}
	for _, c := range []struct {
		title       string
		name        string
		first, last int // the columns that show
	}{
		{"hp:.3", "bar_left", 0, 6},
		{"hp:.3", "bar_right", 3, 9},
		{"hp:0", "bar_left", 0, 9},
		{"hp:1", "bar_left", 1, 0},
	} {
		e := clips[c.name]
		var text string
		for _, p := range ov.Pieces(HudGlobals{"#hud_title_text_string": c.title}, "") {
			if p.Font == e.Font {
				text += p.Text
			}
		}
		at, end := glyphPlaces(t, files, e.Font, text)
		if len(at) != c.last-c.first+1 || end != 0 {
			t.Errorf("%s %s: %d columns, ends at %d", c.title, c.name, len(at), end)
		}
		for j := c.first; j <= c.last; j++ {
			if x, ok := at[[]rune(hudGlyph(j))[0]]; !ok || x != j {
				t.Errorf("%s %s: column %d at %d", c.title, c.name, j, x)
			}
		}
	}
	up := clips["bar_up"]
	for _, p := range ov.Pieces(HudGlobals{"#hud_title_text_string": "hp:.5"}, "") {
		if p.Font == up.Font {
			at, end := glyphPlaces(t, files, up.Font, p.Text)
			if _, ok := at[[]rune(hudGlyph(2))[0]]; !ok || len(at) != 1 || end != 0 {
				t.Errorf("up at half: %v ends at %d", at, end)
			}
		}
	}
}

// A panel is the sidebar's by what it reads, not by its name: a title's panel called "sidebar"
// is the overlay's, the scoreboard's panel is not, its background neither.
func TestHudOverlaySidebarByReading(t *testing.T) {
	res := hudTestConvert(t, `
	 "my_sidebar":{"type":"image","texture":"textures/back","size":[60,20],"controls":[
	  {"text":{"type":"label","text":"#hud_title_text_string","bindings":[{"binding_name":"#hud_title_text_string"}]}}]},
	 "board":{"type":"panel","size":[60,30],"controls":[
	  {"back":{"type":"image","texture":"textures/back","size":[60,30]}},
	  {"head":{"type":"label","text":"#objective_sidebar_name","bindings":[{"binding_name":"#objective_sidebar_name"}]}}]}`,
		[]string{"my_sidebar", "board"}, map[string]any{"pack/textures/back.png": solidPic(4, 4, color.NRGBA{0, 0, 0, 255})})
	var names []string
	for _, e := range res.HudOverlay.Elems {
		names = append(names, e.Name)
	}
	if got := strings.Join(names, " "); got != "my_sidebar text" {
		t.Errorf("elements %q, want the title's panel alone", got)
	}
}

// A panel that keeps the last title with its marker (the title preserve pattern) goes on showing
// it when other titles come.
func TestHudOverlayKeptTitle(t *testing.T) {
	res := hudTestConvert(t, `
	 "keep":{"type":"panel","size":[100,20],"controls":[
	  {"data":{"type":"panel","size":[0,0],"bindings":[
	    {"binding_name":"#hud_title_text_string"},
	    {"binding_name":"#hud_title_text_string","binding_name_override":"#preserved_text","binding_condition":"visibility_changed"},
	    {"binding_type":"view","source_property_name":"(not (#hud_title_text_string = #preserved_text) and not ((#hud_title_text_string - 'sb:') = #hud_title_text_string))","target_property_name":"#visible"}]}},
	  {"text":{"type":"label","text":"#t","bindings":[{"binding_type":"view","source_control_name":"data","source_property_name":"(#preserved_text - 'sb:')","target_property_name":"#t"}]}}]}`,
		[]string{"keep"}, nil)
	ov := res.HudOverlay
	k := HudKeep{"#hud_title_text_string", "sb:"}
	if len(ov.Keeps) != 1 || ov.Keeps[0] != k {
		t.Fatalf("keeps %v", ov.Keeps)
	}
	shows := func(g HudGlobals) string {
		var s strings.Builder
		for _, p := range ov.Pieces(g, "") {
			if p.Font != HudSpaceFont {
				s.WriteString(p.Text)
			}
		}
		return s.String()
	}
	for _, c := range []struct{ title, kept, want string }{
		{"sb:Money", "sb:Money", "Money"},
		{"Welcome", "sb:Money", "Money"},
		{"", "sb:Money", "Money"},
		{"sb:More", "sb:More", "More"},
	} {
		g := HudGlobals{"#hud_title_text_string": c.title, HudKeptKey(k): c.kept}
		if got := shows(g); got != c.want {
			t.Errorf("title %q after %q: %q, want %q", c.title, c.kept, got, c.want)
		}
	}
	if got := shows(HudGlobals{}); got != "" {
		t.Errorf("before any title: %q", got)
	}
}

// A sidebar with a clipped bar, a part of a sheet, a tiled strip and a faded gray picture is
// still drawn, each as the client draws it.
func TestSidebarPictureLooks(t *testing.T) {
	pic := image.NewNRGBA(image.Rect(0, 0, 16, 8))
	for y := range 8 {
		for x := range 16 {
			pic.SetNRGBA(x, y, color.NRGBA{uint8(x * 16), uint8(y * 32), 200, 255})
		}
	}
	row := func(name, more string) string {
		return `{"` + name + `":{"type":"image","texture":"textures/pic",` + more + `,"anchor_from":"top_left","anchor_to":"top_left"}}`
	}
	res := hudTestConvert(t, `
	 "board":{"type":"panel","size":[80,30],"anchor_from":"right_middle","anchor_to":"right_middle",
	  "bindings":[{"binding_name":"#objective_sidebar_name"}],"controls":[`+
		row("bar", `"size":[40,4],"clip_ratio":0.25,"clip_direction":"left"`)+`,`+
		row("part", `"size":[8,8],"uv":[8,0],"uv_size":[8,8],"offset":[0,4]`)+`,`+
		row("strip", `"size":[48,8],"tiled":true,"offset":[0,12]`)+`,
	   {"faded":{"type":"panel","size":[16,8],"alpha":0.5,"propagate_alpha":true,"offset":[0,20],"anchor_from":"top_left","anchor_to":"top_left","controls":[`+
		row("gray", `"size":[16,8],"grayscale":true`)+`]}}]}`,
		[]string{"board"}, map[string]any{"pack/textures/pic.png": pic})
	if res.Side == nil {
		t.Fatalf("no sidebar: %v", res.Stats.Missing)
	}
	d := &SideData{Title: "a"}
	if v, why := res.Side.View(d); v == nil {
		t.Fatalf("not drawn: %q", why)
	}
	dl, ok := res.Side.sideLib().layoutSide(d, false)
	if !ok {
		t.Fatal(dl.Missing)
	}
	got := map[string]int{}
	for _, im := range dl.Images {
		got[im.Tex] = im.W
	}
	want := map[string]int{"textures/pic#c0,0,12,8": 30, "textures/pic#c8,0,16,8": 8, "textures/pic|255|t16,8": 48, "textures/pic#g|128": 16}
	if !maps.Equal(got, want) {
		t.Errorf("pictures %v", got)
	}
}

// A pack's hearts, armour and crosshair replace Java's HUD sprites; the game's own pictures in a
// pack do not.
func TestHudSprites(t *testing.T) {
	dir := t.TempDir()
	red, gray := solidPic(9, 9, color.NRGBA{255, 0, 0, 255}), solidPic(9, 9, color.NRGBA{9, 9, 9, 255})
	writePNG(t, filepath.Join(dir, "game/textures/ui/armor_full.png"), gray)
	writePNG(t, filepath.Join(dir, "pack/textures/ui/armor_full.png"), gray)
	writePNG(t, filepath.Join(dir, "pack/textures/ui/heart.png"), red)
	writePNG(t, filepath.Join(dir, "pack/textures/ui/hardcore/heart.png"), red)
	writePNG(t, filepath.Join(dir, "pack/textures/ui/cross_hair.png"), solidPic(16, 16, color.NRGBA{1, 2, 3, 255}))
	game, _ := ReadDir(filepath.Join(dir, "game"))
	pack, _ := ReadDir(filepath.Join(dir, "pack"))
	res, err := Convert(&Input{Packs: []*Source{pack}, GameUI: game})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	files := unzipAll(t, res.Zip)
	for name := range files {
		if s, ok := strings.CutPrefix(name, "assets/minecraft/textures/gui/sprites/hud/"); ok {
			got = append(got, strings.TrimSuffix(s, ".png"))
		}
	}
	slices.Sort(got)
	if want := []string{"crosshair", "heart/full", "heart/hardcore_full"}; !slices.Equal(got, want) {
		t.Errorf("sprites %v", got)
	}
	c, err := png.DecodeConfig(bytes.NewReader(files["assets/minecraft/textures/gui/sprites/hud/crosshair.png"]))
	if err != nil || c.Width != 15 || c.Height != 15 {
		t.Errorf("crosshair %dx%d %v", c.Width, c.Height, err)
	}
	if res.Empty() {
		t.Error("a pack with its own hearts is not empty")
	}
}

// A nine-slice as wide as a part of the screen is drawn as its nine parts, its borders from a
// sidecar's base_size in the picture's own pixels; a control's own nineslice_size does the same.
// A tiled picture repeats.
func TestHudOverlayNineAndTiled(t *testing.T) {
	sizes := func(res *Result, name string) []string {
		files := unzipAll(t, res.Zip)
		var out []string
		for _, e := range res.HudOverlay.Elems {
			if e.Name == name {
				c, err := png.DecodeConfig(bytes.NewReader(files["assets/delta/textures/"+e.Tex+".png"]))
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, fmt.Sprintf("%dx%d", c.Width, c.Height))
			}
		}
		return out
	}
	res := hudTestConvert(t, `
	 "wide":{"type":"image","texture":"textures/frame","size":["50%",20]},
	 "own":{"type":"image","texture":"textures/plain","size":[40,20],"nineslice_size":[2,3]},
	 "strip":{"type":"image","texture":"textures/plain","size":[24,16],"tiled":true}`,
		[]string{"wide", "own", "strip"}, map[string]any{
			"pack/textures/frame.png":  solidPic(32, 32, color.NRGBA{10, 20, 30, 255}),
			"pack/textures/frame.json": `{"nineslice_size":3,"base_size":[16,16]}`,
			"pack/textures/plain.png":  solidPic(8, 8, color.NRGBA{40, 50, 60, 255}),
		})
	if got := sizes(res, "wide"); len(got) != 9 || got[0] != "6x6" || got[4] != "20x20" || got[8] != "6x6" {
		t.Errorf("sidecar nine-slice: %v", got)
	}
	if got := sizes(res, "own"); len(got) != 9 || got[0] != "2x3" || got[4] != "4x2" {
		t.Errorf("the control's nine-slice: %v", got)
	}
	if got := sizes(res, "strip"); len(got) != 1 || got[0] != "24x16" {
		t.Errorf("tiled: %v", got)
	}
}

// An item keeps its shape in a wide box; a control with a renderer of the game's the overlay has
// nothing for is named in the report.
func TestHudOverlayItemShapeAndRenderers(t *testing.T) {
	res := hudTestConvert(t, `
	 "icon":{"type":"custom","renderer":"inventory_item_renderer","size":[48,16],"property_bag":{"#item_name":"minecraft:diamond"}},
	 "more":{"type":"custom","renderer":"made_up_renderer","size":[9,9]},
	 "words":{"type":"label","text":"x"}`,
		[]string{"icon", "more", "words"}, nil)
	ov := res.HudOverlay
	if !strings.Contains(strings.Join(ov.Report, "\n"), `"made_up_renderer"`) {
		t.Errorf("report %v", ov.Report)
	}
	found := false
	for _, e := range ov.Elems {
		if e.Name == "icon" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no item: %v", ov.Report)
	}
}

// A long title in a narrow label is wrapped at the label's width, as the helper measures it.
func TestHudOverlayWraps(t *testing.T) {
	if os.Getenv("DELTA_JSONUI_HELPER") == "" {
		t.Skip("no layout helper (DELTA_JSONUI_HELPER)")
	}
	res := hudTestConvert(t, `"words":{"type":"label","size":[60,"default"],"text":"#hud_title_text_string",
	 "bindings":[{"binding_name":"#hud_title_text_string"}]}`, []string{"words"}, nil)
	ov := res.HudOverlay
	g := HudGlobals{"#hud_title_text_string": "one two three four five six"}
	vals := ov.eng.overlay(g, ov.Perlin, false)
	for _, v := range vals {
		if strings.Contains(v.Text, "\n") {
			return
		}
	}
	t.Errorf("not wrapped: %+v", vals)
}

// A picture whose texture is built from the title shows the picture the title names.
func TestHudOverlayBoundTexture(t *testing.T) {
	res := hudTestConvert(t, `"icon":{"type":"image","texture":"#tex","size":[16,16],"bindings":[
	   {"binding_name":"#hud_title_text_string"},
	   {"binding_type":"view","source_property_name":"('textures/ui/made/' + (#hud_title_text_string - 'icon:'))","target_property_name":"#tex"}]}`,
		[]string{"icon"}, map[string]any{
			"pack/textures/ui/made/one.png": solidPic(8, 8, color.NRGBA{1, 2, 3, 255}),
			"pack/textures/ui/made/two.png": solidPic(8, 8, color.NRGBA{4, 5, 6, 255}),
		})
	ov := res.HudOverlay
	if ov == nil || len(ov.Elems) != 1 || ov.Elems[0].Clip == nil || len(ov.Elems[0].Clip.Paths) != 2 {
		t.Fatalf("overlay %+v", ov)
	}
	shown := func(title string) string {
		var s strings.Builder
		for _, p := range ov.Pieces(HudGlobals{"#hud_title_text_string": title}, "") {
			if p.Font != HudSpaceFont {
				s.WriteString(p.Text)
			}
		}
		return s.String()
	}
	one, two := shown("icon:one"), shown("icon:two")
	if !strings.HasPrefix(one, hudGlyph(0)) || !strings.HasPrefix(two, hudGlyph(1)) {
		t.Errorf("glyphs %q %q", one, two)
	}
	if got := shown("icon:none"); got != "" {
		t.Errorf("a picture the pack has not: %q", got)
	}
}
