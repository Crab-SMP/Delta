package javapack

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// The overlay's pictures in the size and the shape Bedrock draws them, cut into the glyphs Java can
// draw (at most hudMaxGlyph pixels a side), and the thin letters of texts Bedrock's own font has
// not all characters of.

// hudDetail is the most pixels of a picture per GUI pixel: whole pixels at GUI scale 2, 3 and 6.
const hudDetail = 6

// hudPicturePixels is the most pixels of a picture at hudDetail; a larger one has half of it.
const hudPicturePixels = 4 << 20

// tiles adds a picture at x, y, w by h: a nine-slice as its parts, a tiled one as its tiles,
// any other stretched or fitted to its box.
func (ui *hudUI) tiles(name, tex string, node map[string]any, src *image.NRGBA, x, y, w, h lin, layer float64) bool {
	gw, gh := w.A*hudLayoutW1+w.B, h.A*hudLayoutH1+h.B // its size in GUI pixels
	if gw <= 0 || gh <= 0 {
		return false
	}
	fixed := w.A == 0 && h.A == 0
	nine, base, isNine := [4]int{}, [2]float64{}, false
	if t := ui.b.lib().textures[strings.ToLower(trimPicExt(tex))]; t != nil {
		nine, isNine = t.nine, t.isNine
		base = [2]float64{float64(t.base[0]), float64(t.base[1])}
	}
	if own := nineOf(node["nineslice_size"]); own != nil && *own != [4]int{} {
		nine, isNine = *own, true
	}
	if bw, bh, ok := numPair(node["base_size"]); ok && bw > 0 && bh > 0 {
		base = [2]float64{bw, bh}
	}
	tiled := node["tiled"] != nil && node["tiled"] != false
	switch {
	case isNine:
		if ui.ninths(name, tex, node, src, nine, base, x, y, w, h, gw, gh, layer) {
			return true
		}
	case tiled:
		sx, sy := 1.0, 1.0
		if a, c, ok := numPair(node["tiled_scale"]); ok && a > 0 && c > 0 {
			sx, sy = a, c
		}
		tw := max(1, int(math.Round(float64(src.Bounds().Dx())*sx)))
		th := max(1, int(math.Round(float64(src.Bounds().Dy())*sy)))
		if big := tileImage(src, tw, th, max(1, int(math.Round(gw))), max(1, int(math.Round(gh)))); big != nil {
			src = big
			if !fixed {
				ui.report(name, "a tiled picture as large as the screen has it at one size")
			}
		}
	case fixed && node["keep_ratio"] != false && node["fill"] != true:
		// Bedrock keeps a picture's shape, in the middle of its box, unless told not to.
		sw, sh := float64(src.Bounds().Dx()), float64(src.Bounds().Dy())
		if f := min(gw/sw, gh/sh); f > 0 {
			nw, nh := sw*f, sh*f
			x, y = x.add(lin{0, (gw - nw) / 2}), y.add(lin{0, (gh - nh) / 2})
			w, h, gw, gh = lin{0, nw}, lin{0, nh}, nw, nh
		}
	}
	return ui.place(name, tex, node, src, x, y, w, h, gw, gh, layer)
}

// ninths adds a nine-slice as its parts: the corners at their size, the edges stretched one way,
// the middle both, so the borders are right at any size of the box. The borders are nine's GUI
// pixels on the screen and, in the picture, as many of its pixels as base_size makes of them.
// False when the box is smaller than its borders, or the overlay is full.
func (ui *hudUI) ninths(name, tex string, node map[string]any, src *image.NRGBA, nine [4]int, base [2]float64, x, y, w, h lin, gw, gh float64, layer float64) bool {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	fx, fy := 1.0, 1.0
	if base[0] > 0 && base[1] > 0 {
		fx, fy = float64(sw)/base[0], float64(sh)/base[1]
	}
	l, t, r, b := float64(nine[0]), float64(nine[1]), float64(nine[2]), float64(nine[3])
	sl, st, sr, sb := int(math.Round(l*fx)), int(math.Round(t*fy)), int(math.Round(r*fx)), int(math.Round(b*fy))
	if l+r > gw || t+b > gh || sl+sr > sw || st+sb > sh || len(ui.ov.Elems)+9 > hudMaxElems {
		return false
	}
	// A border as wide as the picture leaves no middle: its last column or row is stretched.
	mid := func(size, a, z int) (int, int) {
		if a+z < size {
			return a, size - z
		}
		m := max(0, min(a, size)-1)
		return m, m + 1
	}
	mx0, mx1 := mid(sw, sl, sr)
	my0, my1 := mid(sh, st, sb)
	xs := [3][2]int{{0, sl}, {mx0, mx1}, {sw - sr, sw}}
	ys := [3][2]int{{0, st}, {my0, my1}, {sh - sb, sh}}
	at := [3][2]lin{{x, {0, l}}, {x.add(lin{0, l}), w.add(lin{0, -l - r})}, {x.add(w).add(lin{0, -r}), {0, r}}}
	down := [3][2]lin{{y, {0, t}}, {y.add(lin{0, t}), h.add(lin{0, -t - b})}, {y.add(h).add(lin{0, -b}), {0, b}}}
	added := false
	for j, row := range ys {
		for i, col := range xs {
			pw, ph := at[i][1], down[j][1]
			dw, dh := pw.A*hudLayoutW1+pw.B, ph.A*hudLayoutH1+ph.B
			if col[1] <= col[0] || row[1] <= row[0] || dw <= 0 || dh <= 0 {
				continue
			}
			part := crop(src, image.Rect(col[0], row[0], col[1], row[1]))
			added = ui.place(name, tex, node, part, at[i][0], down[j][0], pw, ph, dw, dh, layer) || added
		}
	}
	return added
}

// tileImage is src repeated in tiles of tw x th GUI pixels from the top left of a box of w x h,
// at src's own detail; nil when that is too large a picture.
func tileImage(src *image.NRGBA, tw, th, w, h int) *image.NRGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	f := max(1, min(4, max((sw+tw-1)/tw, (sh+th-1)/th)))
	if w*h > hudPicturePixels/(f*f) {
		return nil
	}
	big := image.NewNRGBA(image.Rect(0, 0, w*f, h*f))
	for y := range h * f {
		sy := (2*(y%(th*f)) + 1) * sh / (2 * th * f)
		for x := range w * f {
			big.SetNRGBA(x, y, src.NRGBAAt((2*(x%(tw*f))+1)*sw/(2*tw*f), sy))
		}
	}
	return big
}

// place adds a picture stretched to x, y, w, h (gw x gh GUI pixels), cut into glyphs.
func (ui *hudUI) place(name, tex string, node map[string]any, src *image.NRGBA, x, y, w, h lin, gw, gh float64, layer float64) bool {
	detail := float64(hudDetail)
	if gw*gh*detail*detail > hudPicturePixels {
		detail /= 2
	}
	if tw, th := int(math.Ceil(gw*detail)), int(math.Ceil(gh*detail)); tw < src.Bounds().Dx() && th < src.Bounds().Dy() {
		src = shrink(src, tw, th)
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	file := ui.b.safeName("hudtex", strings.TrimPrefix(strings.ToLower(tex), "textures/"))
	alpha := 1.0
	if a, ok := node["alpha"].(float64); ok {
		alpha = a
	}
	added := false
	for ty := 0; ty < sh; ty += hudMaxGlyph {
		for tx := 0; tx < sw; tx += hudMaxGlyph {
			r := image.Rect(tx, ty, min(tx+hudMaxGlyph, sw), min(ty+hudMaxGlyph, sh))
			ink := inkWidth(src, r)
			if ink == 0 {
				continue
			}
			part := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
			draw.Draw(part, part.Bounds(), src, r.Min, draw.Src)
			var buf bytes.Buffer
			if encodePNG(&buf, part) != nil {
				return added
			}
			k := len(ui.ov.Elems)
			f := file + "_" + strconv.Itoa(k)
			ui.b.files["assets/"+Namespace+"/textures/hud/"+f+".png"] = buf.Bytes()
			ui.add(HudElem{Name: name, Image: true, Advance: ink + 1, Font: Namespace + ":hud/e" + strconv.Itoa(k), Tex: "hud/" + f, GlyphH: r.Dy()},
				hudLayout{
					x: x.add(w.mul(float64(tx) / float64(sw))), y: y.add(h.mul(float64(ty) / float64(sh))),
					sx:    "(" + w.glsl("ui.x") + "/" + glslFloat(float64(sw)) + ")",
					sy:    "(" + h.glsl("ui.y") + "/" + glslFloat(float64(sh)) + ")",
					alpha: alpha,
				}, layer)
			added = true
		}
	}
	return added
}

// The thin letters are at characters of their own in the line fonts, beside the usual ones; bold
// ones apart (Java would move their second copy a whole pixel).
const (
	thinFirst = 0xA000
	thinBold  = 0xA100
	thinCellW = 9
	thinCellH = 16
)

// thinText reports whether Bedrock draws a text in its thin letters: it has a character that is
// neither in the usual font nor one of the packs' own.
func thinText(s string) bool {
	for _, r := range s {
		if r > 0x7F && r != 0xA0 && r != '\u00a7' && !privateRune(r) && !unicode.IsControl(r) {
			if _, ok := hudAdvance[r]; !ok {
				return true
			}
		}
	}
	return false
}

func thinRune(r rune, bold bool) rune {
	if thinHex[r] == "" {
		r = '?'
	}
	if bold {
		return thinBold + r
	}
	return thinFirst + r
}

// thinRows are the characters of the thin letters' picture: Latin-1, then the same bold.
func thinRows() []string {
	var out []string
	for _, base := range []rune{thinFirst, thinBold} {
		for row := rune(0); row < 16; row++ {
			rs := make([]rune, 16)
			any := false
			for i := range rs {
				if c := row*16 + rune(i); thinHex[c] != "" {
					rs[i], any = base+c, true
				}
			}
			if !any {
				rs = make([]rune, 16)
			}
			out = append(out, string(rs))
		}
	}
	return out
}

// thinSheet draws the thin letters, their ink at the left of the cell, and measures them.
var thinSheet = sync.OnceValues(func() (*image.NRGBA, map[rune]int) {
	img := image.NewNRGBA(image.Rect(0, 0, 16*thinCellW, 32*thinCellH))
	adv := map[rune]int{}
	for c, hex := range thinHex {
		var rows [thinCellH]uint64
		var all uint64
		for i := range rows {
			rows[i], _ = strconv.ParseUint(hex[2*i:2*i+2], 16, 8)
			all |= rows[i]
		}
		left := 0
		for left < 7 && all&(0x80>>left) == 0 {
			left++
		}
		for b, base := range []rune{thinFirst, thinBold} {
			at := image.Pt(int(c%16)*thinCellW, (b*16+int(c/16))*thinCellH)
			ink := 0
			for y, bits := range rows {
				for x := left; x < 8; x++ {
					if bits&(0x80>>x) == 0 {
						continue
					}
					for d := 0; d <= b; d++ {
						img.SetNRGBA(at.X+x-left+d, at.Y+y, color.NRGBA{255, 255, 255, 255})
						ink = max(ink, x-left+d+1)
					}
				}
			}
			adv[base+c] = int(0.5+float32(ink)*0.5) + 1 // as the client rounds it (letterFace.set)
		}
	}
	return img, adv
})

func thinAdvances() map[rune]int {
	_, adv := thinSheet()
	return adv
}

func (ui *hudUI) thinLetters() {
	img, _ := thinSheet()
	var buf bytes.Buffer
	if encodePNG(&buf, img) == nil {
		ui.b.files["assets/"+Namespace+"/textures/hud/thin.png"] = buf.Bytes()
	}
}
