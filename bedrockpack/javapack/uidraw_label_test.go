package javapack

import (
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
