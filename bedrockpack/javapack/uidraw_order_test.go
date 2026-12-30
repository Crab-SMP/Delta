package javapack

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ezchr/delta/bedrockpack/jsonui"
)

// boxEmits are the pieces of a picture filling a box, cut at the screen's lines.
func boxEmits(x, y, w, h, order int) []*uiEmit {
	var out []*uiEmit
	for row := y / uiRow; row*uiRow < y+h; row++ {
		from, to := max(y, row*uiRow), min(y+h, (row+1)*uiRow)
		out = append(out, &uiEmit{x: x, row: row, bottom: row, skip: from - row*uiRow, h: to - from, advance: w + 1, order: order})
	}
	return out
}

// hidden is how many rows of pixels of later glyphs are painted under earlier ones, as the client
// paints: line by line, a line in order.
func hidden(all []*uiEmit) (rows int) {
	for _, a := range all {
		for _, b := range all {
			if a.order < b.order && a.line > b.line && a.overlapsX(b) {
				rows = max(rows, a.sharedRows(b))
			}
		}
	}
	return rows
}

// A slot's frame, the item's picture on it and a translucent cover over both: each is painted over
// the one before, wherever the slot lies on the lines.
func TestIconUnderCover(t *testing.T) {
	for _, size := range []int{10, 12, 14, 16} {
		boxes := map[int]bool{size: true}
		for off := 0; off < uiRow; off++ {
			screen := func(a *DrawAtlas, cover bool) []*uiEmit {
				slot := 40 + off
				all := boxEmits(8, slot, size+8, size+8, 0)
				e := a.iconEmit(DrawImage{Tex: "textures/items/apple", X: 12, Y: slot + 4, W: size, H: size}, 1)
				all = append(all, e)
				if cover {
					all = append(all, boxEmits(8, slot, size+8, size+8, 2)...)
				}
				resolveLines(all, 12, uiMaxDY)
				return all
			}
			plain := func() *DrawAtlas {
				have := map[int]map[iconVariant]bool{}
				a := &DrawAtlas{icons: true, have: have}
				f, c, _ := vanillaIcon(iconKey("textures/items/apple.png"))
				idx := slices.Index(vanillaIconFiles(), "item/apple")
				if g, r := gameFont(idx); g != f || r != c {
					t.Fatal("apple's number")
				}
				have[idx] = map[iconVariant]bool{}
				if size == iconCell {
					for _, k := range plainLifts {
						have[idx][iconVariant{size, k}] = true
					}
				} else {
					for _, v := range usedIconVariants(boxes) {
						have[idx][v] = true
					}
				}
				return a
			}
			// With the glyphs of the first conversion: the frame is never over the icon, and at
			// most two rows of the cover are under it.
			a := plain()
			if n := hidden(screen(a, true)); n > 2 {
				t.Errorf("size %d at %d: %d rows painted in the wrong order", size, off, n)
			}
			// With the variants asked for, at most the one row that does not move an icon.
			for _, w := range a.Wants() {
				addWant(a, w)
			}
			if n := hidden(screen(a, true)); n > 1 {
				t.Errorf("size %d at %d, wanted variants: %d rows", size, off, n)
			}
			// Nothing over it: the icon stands where it did.
			b := plain()
			all := screen(b, false)
			if e := all[len(all)-1]; e.line*uiRow+e.dy < 44+off-2 || e.line*uiRow+e.dy > 44+off+2 {
				t.Errorf("size %d at %d: icon moved to %d", size, off, e.line*uiRow+e.dy)
			}
		}
	}
}

func addWant(a *DrawAtlas, w string) {
	p := strings.Split(w, "|")
	i := slices.Index(vanillaIconFiles(), p[0])
	size, _ := strconv.Atoi(p[1])
	lift, _ := strconv.Atoi(p[2])
	a.have[i][iconVariant{size, lift}] = true
}

// A bound folder's picture is one big glyph: one that something covers from above is asked for as
// a picture, which the next conversion cuts at the lines.
func TestCoveredBoundPictureWanted(t *testing.T) {
	a := &DrawAtlas{bound: map[string]boundRef{"textures/ui/pets/a": {R: 0xE000, Adv: 33, W: 32, H: 32}},
		boundGroups: []boundGroup{{Size: 32, Sizes: []int{32}, Span: 1}}}
	all := boxEmits(8, 40, 40, 40, 1)
	e := a.boundEmit(DrawImage{Tex: "textures/ui/pets/a", X: 12, Y: 44, W: 32, H: 32}, 0)
	a.PicWants() // boundEmit's own, for the place
	resolveLines(append(all, e), 12, uiMaxDY)
	if w := a.PicWants(); !slices.Contains(w, "textures/ui/pets/a|32|32|8") {
		t.Errorf("not asked for: %v", w)
	}
}

// Click areas as the game's hit test: a button at alpha 0 is not drawn and still takes clicks, a
// disabled one takes none, a clipping panel cuts an area.
func TestClickAreas(t *testing.T) {
	button := func(ctl *jsonui.Control) []DrawHit {
		n := &uiInst{typ: "button", visible: true, ctl: ctl, x: 10, y: 10, w: 40, h: 20,
			vars: map[string]any{"$pressed_button_name": "button.form_button_click"}}
		out := &DrawList{}
		b := &uiBuild{data: &DrawData{}, scale: 1}
		b.emit(n, out, 0, nil)
		if len(out.Images) != 0 {
			t.Error("drawn")
		}
		return out.Hits
	}
	ctl := func(alpha float64, enabled bool) *jsonui.Control {
		return &jsonui.Control{Alpha: alpha, Visible: true, Props: map[string]any{}, Bag: map[string]any{"#enabled": enabled}}
	}
	if h := button(ctl(0, true)); len(h) != 1 || h[0].H != 20 {
		t.Errorf("alpha 0: %v", h)
	}
	if h := button(ctl(1, false)); len(h) != 0 {
		t.Errorf("disabled: %v", h)
	}
	cut := ctl(1, true)
	cut.Rect, cut.Clip = [4]float64{10, 10, 40, 20}, &[4]float64{0, 0, 100, 16}
	if h := button(cut); len(h) != 1 || h[0].H != 6 || h[0].W != 40 {
		t.Errorf("clipped: %v", h)
	}
}

// A higher layer's area lies over a lower one, and a line is the topmost area's that covers half
// of it or half of itself: a small button across two lines of a row is clicked on both.
func TestClickOrder(t *testing.T) {
	hits := []DrawHit{{X: 0, Y: 0, W: 100, H: 27, Button: 0, layer: 1}, {X: 80, Y: 5, W: 8, H: 8, Button: 1, layer: 5},
		{X: 0, Y: 14, W: 40, H: 20, Button: 2, layer: 1}}
	hits[0], hits[1] = hits[1], hits[0]
	sortHits(hits)
	c := (&DrawAtlas{}).Compile(&DrawList{W: 100, H: 36, Hits: hits})
	at := func(line, x int) int {
		n := 0
		for _, r := range c.Lines[line] {
			for _, ch := range r.Text {
				if k := int(ch) - spaceBase; k >= 0 && k < 16 {
					n += 1 << k
				}
			}
			if n > x {
				if r.Click < 0 {
					return -1
				}
				return c.Hits[r.Click].Button
			}
		}
		return -1
	}
	for _, w := range [][3]int{{0, 84, 1}, {1, 84, 1}, {0, 10, 0}, {1, 10, 0}, {2, 10, 2}, {2, 60, 0}, {3, 10, 2}} {
		if got := at(w[0], w[1]); got != w[2] {
			t.Errorf("line %d x %d: button %d, want %d", w[0], w[1], got, w[2])
		}
	}
}
