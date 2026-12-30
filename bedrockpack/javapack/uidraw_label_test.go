package javapack

import "testing"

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
