package javapack

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// The glyphs of shader-placed menus as the encoder looks them up, and how a part of a picture
// first seen when a form is drawn is put together from them.

// gpuAtlas is the glyphs a pack has for shader-placed menus. All of it is kept with the
// conversion (persist.go).
type gpuAtlas struct {
	Tex   map[string]*gpuTex // by texture key, variants (gpuVariant) too
	Solid map[uint32]rune    // rects of one colour
	Grid  []rune             // 16 steps a channel
	Icons map[rune]gpuPage   // private-use pages, by page
	// The letters: Plain a pack's own sheet or the client's (Tall: the renderer's cells start
	// three units above those), More the game's for what that lacks, in cells of 12 units; Ten the
	// title font at the details of gpuTenCells; Page the Unicode pages'.
	Tall  bool
	Plain map[rune]rune
	More  map[rune]rune
	Ten   [3]map[rune]rune
	Page  map[rune]rune
	// Stats
	Glyphs, Sheets, Bytes int
}

// gpuPage is a sheet of icons: its glyphs by the character's low byte, its cells in texels of the
// file (FW, FH) and as made.
type gpuPage struct {
	R            []rune
	W, H, FW, FH int
	Small        bool // in gpuFont3 too
}

// gpuTex is a picture's glyphs.
type gpuTex struct {
	W, H   int  // texels, as made (a big one is made smaller)
	FW, FH int  // and of the file
	Small  bool // its glyphs are in gpuFont3 too
	One    bool // every texel is Colour at Alpha: no glyphs
	Colour uint32
	Alpha  int
	// Rects are the parts with a glyph of their own (0: nothing in it shows): gpuRect's key.
	Rects map[gpuKey]rune
	// Rows are glyphs one texel high of the columns u, u+w; Cols one texel wide of the rows v, v+h.
	Rows, Cols map[[2]int32][]rune
	// X and Y are where a part too large for one glyph is cut.
	X, Y []int32
}

// gpuKey is a part of a picture: u, v, width and height in sixteenths of a texel, a negative size
// mirrors it (u and v are its left and top all the same).
type gpuKey [4]int32

func gpu16(v float64) int32 { return int32(math.Floor(v*16 + 0.5)) }

func gpuRect(src [4]float64) gpuKey {
	k := gpuKey{gpu16(src[0]), gpu16(src[1]), gpu16(src[0]+src[2]) - gpu16(src[0]), gpu16(src[1]+src[3]) - gpu16(src[1])}
	if k[2] < 0 {
		k[0] += k[2]
	}
	if k[3] < 0 {
		k[1] += k[3]
	}
	return k
}

// span is the part's place along an axis, and whether it is mirrored.
func (k gpuKey) span(axis int) (from, size int32, flip bool) {
	if from, size = k[axis], k[axis+2]; size < 0 {
		return from, -size, true
	}
	return from, size, false
}

func gpuVariant(key string, rgb uint32, gray bool) string {
	if gray {
		key = variantKey(key, "g")
	}
	if rgb != 0xFFFFFF {
		key = variantKey(key, fmt.Sprintf("t%06x", rgb))
	}
	return key
}

// gpuPiece is a glyph in a box of the canvas.
type gpuPiece struct {
	r              rune
	x0, y0, x1, y1 float64
}

// gpuLayer is a rect of one colour of the palette.
type gpuLayer struct {
	r     rune
	alpha uint8
}

// solids are the glyphs that show a colour at an alpha, one over the other: one for a colour the
// conversion saw, else the nearest of the palette and a fainter one over it that makes up for
// what is missing.
func (g *gpuAtlas) solids(rgb uint32, alpha uint8) []gpuLayer {
	if r, ok := g.Solid[rgb]; ok {
		return []gpuLayer{{r, alpha}}
	}
	if len(g.Grid) < 4096 {
		return nil
	}
	near := func(c [3]float64) (i int, at [3]float64) {
		for k := range 3 {
			n := max(0, min(15, round(c[k]/17)))
			i, at[k] = i<<4|n, float64(n*17)
		}
		return i, at
	}
	want := [3]float64{float64(rgb >> 16 & 255), float64(rgb >> 8 & 255), float64(rgb & 255)}
	i, have := near(want)
	a := float64(alpha) / 255
	top := math.Max(28.0/255, a/8) // the client leaves out what is fainter than a tenth
	if have == want || top > a*0.6 {
		return []gpuLayer{{g.Grid[i], alpha}}
	}
	under := (a - top) / (1 - top)
	left := under * (1 - top)
	var over [3]float64
	for k := range 3 {
		over[k] = (want[k]*a - have[k]*left) / top
	}
	j, _ := near(over)
	return []gpuLayer{{g.Grid[i], uint8(math.Round(under * 255))}, {g.Grid[j], uint8(math.Round(top * 255))}}
}

// pieces are the glyphs that show the part src of the picture in the box d: its own, else the
// ones it is cut in, else strips of one texel (a cut by a scrolling panel, a bar that is part
// full). ok is false when it needs a cut both ways that no glyph has.
func (t *gpuTex) pieces(src, d [4]float64) (out []gpuPiece, ok bool) {
	k := gpuRect(src)
	if k[2] == 0 || k[3] == 0 { // thinner than the parts are told apart: the texel it is in
		for i := range 2 {
			if k[i+2] == 0 {
				src[i], src[i+2] = math.Max(0, math.Min(float64([2]int{t.W, t.H}[i]-1), math.Floor(src[i]+src[i+2]/2))), 1
			}
		}
		k = gpuRect(src)
	}
	return t.cut(k, d)
}

func (t *gpuTex) cut(k gpuKey, d [4]float64) (out []gpuPiece, ok bool) {
	if r, ok := t.Rects[k]; ok {
		if r != 0 {
			out = append(out, gpuPiece{r, d[0], d[1], d[0] + d[2], d[1] + d[3]})
		}
		return out, true
	}
	for axis, lines := range [2][]int32{t.X, t.Y} {
		from, size, flip := k.span(axis)
		for _, l := range lines {
			if l <= from || l >= from+size {
				continue
			}
			a, b, da, db := k, k, d, d
			a[axis+2], b[axis], b[axis+2] = l-from, l, from+size-l
			part := d[axis+2] * float64(l-from) / float64(size)
			da[axis+2], db[axis], db[axis+2] = part, d[axis]+part, d[axis+2]-part
			if flip {
				a[axis+2], b[axis+2] = -a[axis+2], -b[axis+2]
				da[axis], db[axis] = d[axis]+d[axis+2]-part, d[axis]
			}
			p1, ok1 := t.cut(a, da)
			p2, ok2 := t.cut(b, db)
			if ok1 && ok2 {
				return append(p1, p2...), true
			}
		}
	}
	rows, ok1 := t.strips(k, d, 1, t.Rows)
	cols, ok2 := t.strips(k, d, 0, t.Cols)
	if ok1 && (!ok2 || len(rows) <= len(cols)) {
		return rows, true
	}
	return cols, ok2
}

// strips puts the part together from the glyphs one texel wide (axis 0) or high (axis 1);
// neighbours that look the same are one.
func (t *gpuTex) strips(k gpuKey, d [4]float64, axis int, of map[[2]int32][]rune) ([]gpuPiece, bool) {
	if k[3-axis] < 0 {
		return nil, false
	}
	rs := of[[2]int32{k[1-axis], k[3-axis]}]
	if rs == nil {
		return nil, false
	}
	from, size, flip := k.span(axis)
	if from < 0 || int(from+size) > len(rs)*16 {
		return nil, false
	}
	place := func(v int32) float64 { // of a source place, on the canvas
		f := float64(v-from) / float64(size)
		if flip {
			f = 1 - f
		}
		return d[axis] + d[axis+2]*f
	}
	var out []gpuPiece
	for i := from / 16; i*16 < from+size; {
		j := i + 1
		for j*16 < from+size && rs[j] == rs[i] {
			j++
		}
		a, b := place(max(from, i*16)), place(min(from+size, j*16))
		if a > b {
			a, b = b, a
		}
		if r := rs[i]; r != 0 {
			p := gpuPiece{r, d[0], a, d[0] + d[2], b}
			if axis == 0 {
				p = gpuPiece{r, a, d[1], b, d[1] + d[3]}
			}
			out = append(out, p)
		}
		i = j
	}
	return out, true
}

// nearest is the glyph that has most of the part, over its whole box.
func (t *gpuTex) nearest(src, d [4]float64) []gpuPiece {
	k := gpuRect(src)
	kx, kw, _ := k.span(0)
	ky, kh, _ := k.span(1)
	best, br := -1.0, rune(0)
	var bk gpuKey
	for o, r := range t.Rects {
		if o[2] < 0 || o[3] < 0 {
			continue
		}
		w, h := min(kx+kw, o[0]+o[2])-max(kx, o[0]), min(ky+kh, o[1]+o[3])-max(ky, o[1])
		if w <= 0 || h <= 0 {
			continue
		}
		in := float64(w) * float64(h)
		v := in / (float64(kw)*float64(kh) + float64(o[2])*float64(o[3]) - in)
		if v > best || v == best && slices.Compare(o[:], bk[:]) < 0 {
			best, br, bk = v, r, o
		}
	}
	if br == 0 {
		return nil
	}
	return []gpuPiece{{br, d[0], d[1], d[0] + d[2], d[1] + d[3]}}
}

// How many rects of one colour a part no glyph has is drawn with at most, and one with a colour
// no glyph has.
const (
	gpuPixelRects = 600
	gpuTintRects  = 120
)

// pixels draws a part of a small picture as rects of its texels' colours.
func (e *gpuEnc) pixels(key string, t *gpuTex, src, d [4]float64, rgb uint32, alpha uint8, gray bool, most int) bool {
	img := e.lib.gpuPixels(key)
	if img == nil {
		return false
	}
	fx, fy := float64(img.Bounds().Dx())/float64(t.W), float64(img.Bounds().Dy())/float64(t.H)
	rs := pixelRects(img, [4]float64{src[0] * fx, src[1] * fy, src[2] * fx, src[3] * fy}, d)
	if rs == nil || len(rs) > most {
		return false
	}
	for _, r := range rs {
		c := uint32(r.c.R)<<16 | uint32(r.c.G)<<8 | uint32(r.c.B)
		if gray {
			c = grayed(c)
		}
		e.solid(r.d, tintColor(c, rgb), uint8((int(r.c.A)*int(alpha)+127)/255))
	}
	return true
}

// cutCell draws the part vis of a glyph sheet's cell (at in img) that is drawn in d.
func (e *gpuEnc) cutCell(img *image.NRGBA, at, d, vis [4]float64, rgb uint32, alpha uint8) {
	if img == nil {
		return
	}
	for _, r := range pixelRects(img, cutSource(at, d, vis), vis) {
		a := uint8((int(r.c.A)*int(alpha) + 127) / 255)
		if a < 26 {
			continue // the client leaves such pixels of a glyph out
		}
		e.solid(r.d, tintColor(uint32(r.c.R)<<16|uint32(r.c.G)<<8|uint32(r.c.B), rgb), a)
	}
}

type pixelRect struct {
	d [4]float64
	c color.NRGBA
}

// pixelRects are the texels src of img, drawn in d, as rects of one colour: runs of a row, and
// rows that are the same.
func pixelRects(img *image.NRGBA, src, d [4]float64) []pixelRect {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	type step struct {
		texel  int
		at, to float64
	}
	steps := func(u, uw, at, size float64, n int) (out []step) {
		lo, hi := math.Min(u, u+uw), math.Max(u, u+uw)
		if hi-lo < 1e-6 {
			return []step{{max(0, min(n-1, int(math.Floor(lo)))), at, at + size}}
		}
		for i := int(math.Floor(lo + 1e-3)); float64(i) < hi-1e-3; i++ {
			a, b := (math.Max(lo, float64(i))-u)/uw, (math.Min(hi, float64(i+1))-u)/uw
			if a > b {
				a, b = b, a
			}
			out = append(out, step{max(0, min(n-1, i)), at + size*a, at + size*b})
		}
		slices.SortFunc(out, func(a, b step) int {
			if a.at < b.at {
				return -1
			}
			return 1
		})
		return out
	}
	xs, ys := steps(src[0], src[2], d[0], d[2], w), steps(src[1], src[3], d[1], d[3], h)
	if len(xs)*len(ys) > 1<<14 {
		return nil
	}
	out := []pixelRect{}
	var last []pixelRect // the row before's
	for _, y := range ys {
		var row []pixelRect
		for _, x := range xs {
			c := img.NRGBAAt(x.texel, y.texel)
			if c.A == 0 {
				continue
			}
			if n := len(row); n > 0 && row[n-1].c == c && math.Abs(row[n-1].d[0]+row[n-1].d[2]-x.at) < 1e-6 {
				row[n-1].d[2] = x.to - row[n-1].d[0]
				continue
			}
			row = append(row, pixelRect{[4]float64{x.at, y.at, x.to - x.at, y.to - y.at}, c})
		}
		same := len(row) == len(last)
		for i := 0; same && i < len(row); i++ {
			same = row[i].c == last[i].c && row[i].d[0] == last[i].d[0] && row[i].d[2] == last[i].d[2]
		}
		if same && len(row) > 0 {
			for i := range last {
				out[len(out)-len(last)+i].d[3] = y.to - last[i].d[1]
			}
			continue
		}
		out = append(out, row...)
		last = row
	}
	return out
}

// gpuPixels are the pixels of a small picture, kept; nil for a big one.
func (lib *uiLib) gpuPixels(key string) *image.NRGBA {
	if lib == nil {
		return nil
	}
	if p := lib.paintPixels(key); p != nil {
		return p.img
	}
	return nil
}

func gpuPageKey(page rune) string { return fmt.Sprintf("font/glyph_%02x", page) }

// The kinds of letter cells.
const (
	gpuPlain = iota // a pack's sheet, or the client's
	gpuTall         // the game's, half as high again
	gpuTen
	gpuPaged // a Unicode page's
)

// gpuLetterCell is a letter's square cell on the canvas.
type gpuLetterCell struct {
	r          rune // the glyph
	of         rune // the character
	x, y, side float64
	kind       int
}

// letter reports whether a letter sheet has r.
func (g *gpuAtlas) letter(r rune) bool { return g.Plain[r] != 0 || g.More[r] != 0 }

// gpuTenCells are the details the title font is made at: pixels a cell of 12 units. The client
// takes the nearest texel, so thin letters need one near the screen's.
var gpuTenCells = [3]int{24, 36, 54}

// cell is the cell of a glyph the renderer has at x, y, w wide (s: canvas pixels a letter unit).
func (g *gpuAtlas) cell(r rune, x, y, w, s, sc float64, ten bool, flags int) (gpuLetterCell, bool) {
	if ten && w > 10*s {
		// Three screen pixels a GUI pixel is what most play at.
		best, bd := 0, math.Inf(1)
		for i, c := range gpuTenCells {
			if d := math.Abs(math.Log(12 * s * sc * 3 / float64(c))); d < bd {
				best, bd = i, d
			}
		}
		u := unicode.ToUpper(r)
		if c := g.Ten[best][u]; c != 0 {
			return gpuLetterCell{c, u, x, y, 12 * s, gpuTen}, true
		}
	}
	if flags&glyphFromPage != 0 {
		if c := g.Page[r]; c != 0 {
			return gpuLetterCell{c, r, x, y, w, gpuPaged}, true
		}
	}
	top := 0.0 // of the letters' 8 units, under the renderer's cell
	if g.Tall && flags&glyphFromPage == 0 {
		top = 3 * s
	}
	if c := g.Plain[r]; c != 0 {
		return gpuLetterCell{c, r, x, y + top, 8 * s, gpuPlain}, true
	}
	if c := g.More[r]; c != 0 {
		return gpuLetterCell{c, r, x, y + top - 3*s, 12 * s, gpuTall}, true
	}
	return gpuLetterCell{}, false
}

// gpuLetter is where the pixels of a letter's cell are; nil when they are not here (the client's
// own letters, a page).
func (lib *uiLib) gpuLetter(g *gpuAtlas, c gpuLetterCell) (*image.NRGBA, [4]float64) {
	var none [4]float64
	if lib == nil {
		return nil, none
	}
	find := func(rows []string, r rune) (x, y int, ok bool) {
		for y, row := range rows {
			for x, o := range []rune(row) {
				if o == r {
					return x, y, true
				}
			}
		}
		return 0, 0, false
	}
	switch c.kind {
	case gpuPaged:
		img := lib.gpuSheet("page"+strconv.Itoa(int(c.of>>8)), func() []byte { data, _ := lib.fontFile(gpuPageFile(c.of >> 8)); return data })
		if img == nil {
			return nil, none
		}
		s := float64(img.Bounds().Dx() / 16)
		return img, [4]float64{float64(c.of&15) * s, float64(c.of>>4&15) * s, s, s}
	case gpuTen:
		f := faceOf(withFace(0, lib.paintTen()))
		if f == nil {
			return nil, none
		}
		img := lib.gpuSheet("ten", func() []byte { return f.pngs[0] })
		x, y, ok := find(f.rows, c.of)
		if img == nil || !ok {
			return nil, none
		}
		s := float64(img.Bounds().Dx() / 16)
		return img, [4]float64{float64(x) * s, float64(y) * s, s, s}
	}
	f := faceOf(withFace(0, lib.letters))
	if f == nil {
		return nil, none
	}
	if c.kind == gpuTall && f.more != nil {
		f = f.more
	}
	if f.tall != (c.kind == gpuTall) {
		return nil, none
	}
	img := lib.gpuSheet("letters"+strconv.Itoa(c.kind), func() []byte { return f.png })
	x, y, ok := find(f.rows, c.of)
	if img == nil || !ok {
		return nil, none
	}
	w := float64(img.Bounds().Dx() / 16)
	h := w
	if f.tall {
		h = w * 1.5
		// The cell is as wide as high here: nothing is right of the letter.
		sq := lib.gpuSheet("square", func() []byte { return gpuSquare(img, f.rows) })
		return sq, [4]float64{float64(x) * h, float64(y) * h, h, h}
	}
	return img, [4]float64{float64(x) * w, float64(y) * h, w, h}
}

// gpuSquare is a sheet of cells half as high again as wide with cells as wide as high.
func gpuSquare(img *image.NRGBA, rows []string) []byte {
	w := img.Bounds().Dx() / 16
	h := w * 3 / 2
	out := image.NewNRGBA(image.Rect(0, 0, 16*h, len(rows)*h))
	for y := range len(rows) {
		for x := range 16 {
			for yy := range h {
				from := img.PixOffset(x*w, y*h+yy)
				if from+4*w <= len(img.Pix) {
					copy(out.Pix[out.PixOffset(x*h, y*h+yy):], img.Pix[from:from+4*w])
				}
			}
		}
	}
	var buf bytes.Buffer
	if encodePNG(&buf, out) != nil {
		return nil
	}
	return buf.Bytes()
}

func gpuPageFile(page rune) string {
	return "glyph_" + strings.ToUpper(strconv.FormatInt(int64(page)|0x100, 16)[1:]) + ".png"
}

// gpuSheet is a sheet's pixels, kept.
func (lib *uiLib) gpuSheet(name string, read func() []byte) *image.NRGBA {
	key := "\x00sheet " + name
	if v, ok := lib.paintPix.Load(key); ok {
		img, _ := v.(*image.NRGBA)
		return img
	}
	var img *image.NRGBA
	if src, err := png.Decode(bytes.NewReader(read())); err == nil {
		img = toNRGBA(src)
	}
	lib.paintPix.Store(key, img)
	return img
}

// wantPage asks for a Unicode page's letters with the next conversion.
func (a *DrawAtlas) wantPage(page int) {
	a.wantMu.Lock()
	if a.picWants == nil {
		a.picWants = map[string]bool{}
	}
	a.picWants["page|"+strconv.Itoa(page)] = true
	a.wantMu.Unlock()
}
