package javapack

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/ezchr/delta/bedrockpack/jsonui"
)

// A label scrolled up past its first line in a scrolling panel still draws the lines in view.
func TestScrolledLabelKeepsLaterLines(t *testing.T) {
	b := &uiBuild{lib: &uiLib{}, data: &DrawData{}, scale: 1}
	n := &uiInst{typ: "label", visible: true, y: -10, w: 100, h: 30, clip: &[4]float64{0, 0, 100, 25},
		d: map[string]any{"text": "one\ntwo\nthree"}}
	out := &DrawList{}
	b.emit(n, out, 0, nil)
	if len(out.Texts) != 2 || out.Texts[0].Text != "two" || out.Texts[1].Text != "three" {
		t.Fatalf("lines %+v", out.Texts)
	}
}

// A text the layout engine resolved is drawn as it is, also one that looks like a binding name.
func TestResolvedLabelTextIsLiteral(t *testing.T) {
	b := &uiBuild{lib: &uiLib{}, data: &DrawData{}, scale: 1}
	for _, text := range []string{"#1 Alex", "$5 each"} {
		n := &uiInst{typ: "label", ctl: &jsonui.Control{Props: map[string]any{}, Bag: map[string]any{}, Alpha: 1}, d: map[string]any{"text": text}}
		if got := b.labelText(n); got != text {
			t.Errorf("labelText = %q, want %q", got, text)
		}
	}
}

// Scripts the letter sheets lack are drawn with the client's unifont at its widths, not as '?';
// a space that does not break is a space.
func TestOtherScriptsUseUnifont(t *testing.T) {
	es := textEmits(DrawText{X: 0, Y: 0, W: 100, Text: "a\u00a0\u4e2d\uac00", Color: [3]float64{1, 1, 1}}, 0)
	if len(es) != 2 || es[0].text != "a " || es[1].text != "\u4e2d\uac00" || !es[1].uni || es[1].x != es[0].x+es[0].advance || es[1].advance != 17 {
		for _, e := range es {
			t.Logf("%+v", *e)
		}
		t.Fatal("runs")
	}
	if w := textWidth("a\u00a0b", textNormal); w != textWidth("a b", textNormal) {
		t.Errorf("no-break space width %d", w)
	}
}

// A § code that is no colour does not end the colour carried to the next line.
func TestLastFormatKeepsColourOverUnknownCode(t *testing.T) {
	if got := lastFormat("§a§lx §zy §Az"); got != "§a§l" {
		t.Errorf("lastFormat = %q", got)
	}
}

// drawnX is where a compiled line draws the first occurrence of s, from the line's start.
func drawnX(t *testing.T, line []DrawRun, s string) int {
	t.Helper()
	x := 0
	for _, r := range line {
		for i, c := range r.Text {
			if strings.HasPrefix(r.Text[i:], s) {
				return x
			}
			switch {
			case c >= spaceBase && c < spaceBase+10:
				x += 1 << (c - spaceBase)
			case c >= spaceBase+16 && c < spaceBase+26:
				x -= 1 << (c - spaceBase - 16)
			default:
				x += runeAdvance(c, r.Bold, textNormal)
			}
		}
	}
	t.Fatalf("%q is not on the line", s)
	return 0
}

// The client slants a shifted font's letters about the line's top, which moves them left by a
// quarter of the offset: italic text is moved back.
func TestItalicInShiftedFonts(t *testing.T) {
	for dy, want := range map[int]int{0: 0, 1: 1, 2: 1, 4: 1, 5: 2, 8: 2, 12: 3, 17: 5} {
		if got := italicShift(dy, textNormal); got != want {
			t.Errorf("italicShift(%d) = %d, want %d", dy, got, want)
		}
	}
	a := &DrawAtlas{}
	c := a.Compile(&DrawList{W: 100, H: 18, Texts: []DrawText{
		{X: 10, Y: 8, W: 40, Text: "§oab", Color: [3]float64{1, 1, 1}},
		{X: 60, Y: 8, W: 40, Text: "cd", Color: [3]float64{1, 1, 1}},
	}, Ops: []int{-1, -2}})
	if x, y := drawnX(t, c.Lines[0], "ab"), drawnX(t, c.Lines[0], "cd"); x != 12 || y != 60 {
		t.Errorf("italic at %d, upright at %d", x, y)
	}
}

// A pack's default8 is read in Bedrock's order: its accented letters, which sit where Java's
// ascii.png has nothing, are its own too.
func TestPackLettersInBedrockOrder(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	ink := func(col, row, w int) {
		for x := range w {
			img.SetNRGBA(col*8+x, row*8+3, color.NRGBA{255, 255, 255, 255})
		}
	}
	ink(2, 8, 5) // é, in the ninth row
	ink(0, 0, 4) // À, in the first
	ink(1, 4, 6) // A
	ink(9, 1, 3) // §: never a letter
	var buf bytes.Buffer
	png.Encode(&buf, img)
	f := readLetters(buf.Bytes())
	if f == nil {
		t.Fatal("no letters")
	}
	if f.adv[textNormal]['é'] != 6 || f.adv[textNormal]['À'] != 5 || f.adv[textNormal]['A'] != 7 || f.adv[textNormal]['§'] != 0 {
		t.Fatalf("advances %v", f.adv[textNormal])
	}
	for _, row := range f.rows {
		if len([]rune(row)) != 16 {
			t.Fatalf("row %q", row)
		}
	}
}
