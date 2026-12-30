package javapack

import (
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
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
