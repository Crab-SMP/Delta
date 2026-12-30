package javapack

import (
	"slices"
	"strconv"
	"strings"
	"testing"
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
