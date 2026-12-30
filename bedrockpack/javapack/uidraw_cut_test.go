package javapack

import (
	"fmt"
	"image/color"
	"testing"
)

// A picture sticking out of a scrolling panel is drawn as the part that shows: whole until its
// part has glyphs, when most of it shows.
func TestCutPicture(t *testing.T) {
	lib := loadUILib([]*Source{{files: map[string][]byte{"ui/server_form.json": []byte(`{"namespace":"server_form"}`),
		"textures/badge.png": solidPNG(30, 18, color.NRGBA{255, 255, 255, 255})}}})
	im := picture("textures/badge", 10, 4, 15, 9, 0)
	part, ok := lib.cutPicture(im, 10, 4, 15, 9, 7, 6)
	if !ok || part.Tex != "textures/badge#c0,6,30,18" || part.Y != 7 || part.H != 6 || part.whole == nil || part.whole.Y != 4 {
		t.Fatalf("a third cut off: %+v", part)
	}
	if part, _ = lib.cutPicture(im, 10, 4, 15, 9, 10, 3); part.whole != nil || !part.cut {
		t.Fatalf("mostly cut off: %+v", part)
	}
	// Without glyphs for the part, the whole picture is drawn and the part asked for.
	a := &DrawAtlas{plain: map[string]*plainInfo{"textures/badge": {sizes: map[[2]int][]bandPiece{}}}, nine: map[string]*nineInfo{}}
	part, _ = lib.cutPicture(im, 10, 4, 15, 9, 7, 6)
	a.Compile(&DrawList{W: 40, H: 18, Images: []DrawImage{part}, Ops: []int{0}})
	if w := a.PicWants(); len(w) == 0 || w[0][:len(part.Tex)] != part.Tex {
		t.Fatalf("wants %v", w)
	}
}

// A frame cut by a scrolling panel loses as much of the border on the cut side as is cut off;
// closed until that variant has glyphs.
func TestCutFrame(t *testing.T) {
	lib := loadUILib([]*Source{{files: map[string][]byte{"ui/server_form.json": []byte(`{"namespace":"server_form"}`),
		"textures/row.png": solidPNG(8, 8, color.NRGBA{255, 255, 255, 255}), "textures/row.json": []byte(`{"nineslice_size":[2,1,2,3]}`)}}})
	im := picture("textures/row", 0, 40, 90, 10, 0)
	part := lib.cutFrame(im, 0, 9)
	if part.Tex != "textures/row#c0,0,8,5#n2,1,2,0" || !part.cut || part.whole == nil || part.whole.Tex != "textures/row" {
		t.Fatalf("cut at the bottom: %+v", part)
	}
	if p := lib.cutFrame(im, 0, 1); p.Tex != "textures/row#c0,0,8,7#n2,1,2,2" {
		t.Fatalf("one unit of the bottom border cut: %+v", p)
	}
	if part = lib.cutFrame(im, 4, 0); part.Tex != "textures/row#c0,1,8,8#n2,0,2,3" {
		t.Fatalf("cut at the top: %+v", part)
	}
	if v := lib.makeVariant(part.Tex); v == nil || !v.isNine {
		t.Fatalf("variant %+v", v)
	}
}

// A base_size of the picture's own size leaves a part of it as cut, not stretched back.
func TestCutFrameWithOwnBaseSize(t *testing.T) {
	lib := loadUILib([]*Source{{files: map[string][]byte{"ui/server_form.json": []byte(`{"namespace":"server_form"}`),
		"textures/row.png": solidPNG(8, 8, color.NRGBA{255, 255, 255, 255}), "textures/row.json": []byte(`{"nineslice_size":2,"base_size":[8,8]}`)}}})
	part := lib.cutFrame(picture("textures/row", 0, 40, 90, 6, 0), 0, 2)
	v := lib.makeVariant(part.Tex)
	if v == nil {
		t.Fatalf("no variant for %+v", part)
	}
	if img := v.decode(); img == nil || img.Bounds().Dx() != 8 || img.Bounds().Dy() != 6 {
		t.Fatalf("variant of %s is %v", part.Tex, img.Bounds())
	}
}

// The whole picture behind a cut one stays with it when the drawn part of the screen is moved to
// the dialog's corner.
func TestCutPictureMovesWithTheScreen(t *testing.T) {
	ui := `{"namespace":"server_form","custom_form":{"type":"panel","size":[100,50],"controls":[
	 {"sv":{"type":"scroll_view","size":[100,50],"scroll_view_port":"port","scroll_content":"content","controls":[
	  {"port":{"type":"panel","size":["100%","100%"],"controls":[
	   {"content":{"type":"image","texture":"textures/page","size":[90,60],"keep_ratio":false,"anchor_from":"top_left","anchor_to":"top_left"}}]}}]}}]}}`
	white := color.NRGBA{255, 255, 255, 255}
	lib := loadUILib([]*Source{{files: map[string][]byte{"ui/server_form.json": []byte(ui), "textures/page.png": solidPNG(6, 6, white)}}})
	dl, ok := lib.layoutAt(&DrawData{Custom: []FormElementIn{}, Toggles: map[string]bool{}, Scroll: map[string]int{}}, 1)
	if !ok {
		t.Fatalf("not drawn: %v", dl.Missing)
	}
	if dl.X0 == 0 && dl.Y0 == 0 {
		t.Fatal("the screen was not moved")
	}
	for _, im := range dl.Images {
		if im.cut {
			if im.whole == nil || im.whole.X != im.X || im.whole.Y != im.Y || im.whole.H <= im.H {
				t.Errorf("cut %+v whole %+v", im, im.whole)
			}
			return
		}
	}
	t.Fatalf("nothing cut: %+v", dl.Images)
}

// A line of text that a scrolling panel cuts by its last rows only is drawn (the game shows it,
// cut); one that is mostly out is not.
func TestTextLineAtTheScrollEdge(t *testing.T) {
	label := func(name string, y int, text string) string {
		return fmt.Sprintf(`{"%s":{"type":"label","text":"%s","offset":[0,%d],"anchor_from":"top_left","anchor_to":"top_left"}}`, name, text, y)
	}
	ui := `{"namespace":"server_form","custom_form":{"type":"panel","size":[100,50],"controls":[
	 {"back":{"type":"image","texture":"textures/page","size":[100,50],"keep_ratio":false}},
	 {"sv":{"type":"scroll_view","size":[100,50],"scroll_view_port":"port","scroll_content":"content","controls":[
	  {"port":{"type":"panel","size":["100%","100%"],"controls":[
	   {"content":{"type":"panel","size":[100,80],"anchor_from":"top_left","anchor_to":"top_left","controls":[` +
		label("a", 10, "inside") + "," + label("b", 43, "edge") + "," + label("c", 47, "outside") + `]}}]}}]}}]}}`
	white := color.NRGBA{255, 255, 255, 255}
	lib := loadUILib([]*Source{{files: map[string][]byte{"ui/server_form.json": []byte(ui), "textures/page.png": solidPNG(6, 6, white)}}})
	dl, ok := lib.layoutAt(&DrawData{Custom: []FormElementIn{}, Toggles: map[string]bool{}, Scroll: map[string]int{}}, 1)
	if !ok {
		t.Fatalf("not drawn: %v", dl.Missing)
	}
	got := map[string]bool{}
	for _, x := range dl.Texts {
		got[x.Text] = true
	}
	if !got["inside"] || !got["edge"] || got["outside"] {
		t.Errorf("lines drawn: %v", got)
	}
}

// The shown part of a picture is that picture: the pack's own counts, a form button's does not.
func TestOwnPicturesByPart(t *testing.T) {
	white := color.NRGBA{255, 255, 255, 255}
	lib := loadUILib([]*Source{{files: map[string][]byte{"textures/page.png": solidPNG(6, 6, white), "textures/icon.png": solidPNG(6, 6, white)}}})
	d := &DrawData{Buttons: []FormButtonIn{{Image: "textures/icon"}}}
	has := func(tex string) bool {
		im := DrawImage{Tex: tex + "#c0,0,6,3", W: 6, H: 3, cut: true, whole: &DrawImage{Tex: tex, W: 6, H: 6}}
		return ownPictures(lib, d, &DrawList{Images: []DrawImage{im}})
	}
	if !has("textures/page") {
		t.Error("the pack's picture is not counted")
	}
	if has("textures/icon") {
		t.Error("a button's picture is counted")
	}
}

// A picture of the client's own has no variant for the control's alpha: it is darkened.
func TestClientPictureDarkenedByAlpha(t *testing.T) {
	ui := `{"namespace":"server_form","custom_form":{"type":"panel","size":[100,50],"controls":[
	 {"back":{"type":"image","texture":"textures/page","size":[100,50],"keep_ratio":false}},
	 {"dim":{"type":"image","texture":"textures/blocks/stone","size":[16,16],"alpha":0.5}},
	 {"gone":{"type":"image","texture":"textures/blocks/dirt","size":[16,16],"alpha":0}}]}}`
	white := color.NRGBA{255, 255, 255, 255}
	lib := loadUILib([]*Source{{files: map[string][]byte{"ui/server_form.json": []byte(ui), "textures/page.png": solidPNG(6, 6, white)}}})
	dl, ok := lib.layoutAt(&DrawData{Custom: []FormElementIn{}, Toggles: map[string]bool{}, Scroll: map[string]int{}}, 1)
	if !ok {
		t.Fatalf("not drawn: %v", dl.Missing)
	}
	got := map[string]uint32{}
	for _, im := range dl.Images {
		got[im.Tex] = im.Tint
	}
	if _, there := got["textures/blocks/dirt"]; there || got["textures/blocks/stone"] != 0x808080 {
		t.Errorf("tints %x", got)
	}
}
