package javapack

import (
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
