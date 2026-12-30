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
