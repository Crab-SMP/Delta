package javapack

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

// A label with a character the letter sheet lacks is written wholly in the Unicode pages'
// letters, measured from their ink at half size.
func TestWideLabels(t *testing.T) {
	for s, want := range map[string]bool{"plain é · text": false, "§aicon \ue100": false, "go → there": true, "done ✔": true} {
		if wideLabel(s) != want {
			t.Errorf("wideLabel(%q) = %v", s, !want)
		}
	}
	page := func(cells map[rune][2]int) []byte { // ink from column [0] to [1] of the rune's cell
		img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
		for r, c := range cells {
			for x := c[0]; x <= c[1]; x++ {
				img.SetNRGBA(int(r&15)*16+x, int(r>>4&15)*16+8, color.NRGBA{255, 255, 255, 255})
			}
		}
		var buf bytes.Buffer
		png.Encode(&buf, img)
		return buf.Bytes()
	}
	src := &Source{files: map[string][]byte{
		"font/glyph_00.png": page(map[rune][2]int{'a': {2, 9}, 'b': {0, 0}}),
		"font/glyph_21.png": page(map[rune][2]int{'→': {1, 12}}),
	}}
	_, _, id := facesOf(nil, []*Source{src})
	f := faceOf(withFace(0, id))
	if f == nil || !f.uni {
		t.Fatal("no letters from the pages")
	}
	ts := withFace(textNormal, id)
	// 8 columns, 1 column and 12 columns of ink at half size, and the pixel between letters.
	if a, b, arrow := runeAdvance('a', false, ts), runeAdvance('b', false, ts), runeAdvance('→', false, ts); a != 5 || b != 2 || arrow != 7 {
		t.Fatalf("advances %d %d %d", a, b, arrow)
	}
	if w := textWidth("a →", ts); w != 16 {
		t.Fatalf("width %d", w)
	}
	// The sheets' cells have the ink at their left edge, as Java measures it; the arrow is in
	// the sheet of wide cells.
	// (With a helper's fonts about, the game's letters join these sheets.)
	if f.more == nil || !strings.ContainsRune(strings.Join(f.more.rows, ""), '→') || strings.ContainsRune(strings.Join(f.rows, ""), '→') {
		t.Fatalf("sheets: %q, %+v", f.rows, f.more)
	}
	img, err := png.Decode(bytes.NewReader(f.png))
	if err != nil {
		t.Fatal(err)
	}
	if w := inkWidth(toNRGBA(img), image.Rect(0, 0, 8, 16)); w != 8 {
		t.Fatalf("first letter's ink ends at %d", w)
	}
}
