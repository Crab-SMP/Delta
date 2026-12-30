package javapack

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"slices"
	"testing"
)

// inkSheet is a letter sheet of 16 cells a row, with a bar of ink of the given width in the
// cells of the given letters.
func inkSheet(rows []string, cw, ch int, ink map[rune]int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 16*cw, len(rows)*ch))
	for y, row := range rows {
		for x, r := range []rune(row) {
			for i := range ink[r] {
				img.SetNRGBA(x*cw+i, y*ch+ch/2, color.NRGBA{255, 255, 255, 255})
			}
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

func TestGameLetters(t *testing.T) {
	game := &Source{files: map[string][]byte{
		"font/default8.json": []byte(`{"ascii_character_height":12,"ascii_character_y_offset":-3}`),
		"font/default8.png":  inkSheet(default8Rows[:], 8, 12, map[rune]int{'é': 5, '·': 2, 'A': 7}),
	}}
	id, _, _ := facesOf(game, nil)
	f := faceOf(withFace(0, id))
	if f == nil || !f.tall || f.adv[textNormal]['é'] != 6 || f.adv[textNormal]['·'] != 3 || f.adv[textLarge]['é'] != 9 {
		t.Fatalf("the game's letters: %+v", f)
	}
	// The client's own ASCII stays.
	if _, ok := f.adv[textNormal]['A']; ok {
		t.Fatal("ASCII taken from the game's sheet")
	}
	if w := textWidth("é·", withFace(textNormal, id)); w != 9 {
		t.Fatalf("width = %d, want 9", w)
	}

	// A pack's letters stand over them.
	pack := &Source{files: map[string][]byte{"font/default8.png": inkSheet(uiFontRows[0], 8, 8, map[rune]int{'A': 3})}}
	both, _, _ := facesOf(game, []*Source{pack})
	g := faceOf(withFace(0, both))
	if g == nil || g.more != f || g.adv[textNormal]['A'] != 4 || g.adv[textNormal]['é'] != 6 {
		t.Fatalf("a pack's letters over the game's: %+v", g)
	}
	if own := g.ownAdvances(textNormal); own['A'] != 4 || own['é'] != 0 {
		t.Fatalf("the pack's own letters: %v", own)
	}
	if !slices.ContainsFunc(g.more.rows, func(row string) bool { return slices.Contains([]rune(row), 'é') }) {
		t.Fatalf("é is not in the rows: %q", g.more.rows)
	}
}

// The game's own sidebar is read with the game's letters, so a pack that changes nothing of it
// compares equal and Java's sidebar stays.
func TestGameSideLibLetters(t *testing.T) {
	game := &Source{files: map[string][]byte{
		"font/default8.json": []byte(`{"ascii_character_height":12,"ascii_character_y_offset":-3}`),
		"font/default8.png":  inkSheet(default8Rows[:], 8, 12, map[rune]int{'·': 3}),
	}}
	g, p := gameSideLib(game), loadUILibOn(game, []*Source{{files: map[string][]byte{}}})
	if g.letters == 0 || g.letters != p.letters || g.ten != p.ten || g.uni != p.uni {
		t.Fatalf("faces: game's %d %d %d, a pack's %d %d %d", g.letters, g.ten, g.uni, p.letters, p.ten, p.uni)
	}
}
