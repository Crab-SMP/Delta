package javapack

import (
	"bytes"
	"cmp"
	"encoding/json"
	"image"
	"image/png"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// The text of the layout helper's paint list: glyphs at the places the game's renderer paints
// them, with their colours and styles, so nothing is wrapped, measured or parsed for § codes
// again. paintText puts a text op into the draw list (a line of glyphs per DrawText, icons as
// pictures); paintEmits draws a line with the client's fonts at those places.
//
// Positions are whole drawn pixels, as the list has them: a glyph's quad starts at the pen for
// the letter sheet's characters, with the cell starting three units above the line when the
// sheet's cells are tall (the game's), and half a pixel right of the pen less the empty columns
// for the Unicode pages' characters.

// paintLine is a line of glyphs of a text op.
type paintLine struct {
	lib    *uiLib
	s      float64 // drawn pixels in a letter unit: the letters are 8*s pixels tall
	sh     float64 // the shadow's offset in drawn pixels, 0 none
	mid    float64 // the middle of its text's lines, from the line's X
	glyphs []paintGlyph
}

type paintGlyph struct {
	r     rune
	x     float64 // where its quad starts, from the line's X
	ink   float64 // and where the client's glyph starts
	w     float64 // the quad's width
	rgb   uint32
	alpha uint8
	flags int
	ten   bool // a glyph of the MinecraftTen font
}

// paintPlan is what a converted pack carries for paint list text beyond the drawn screens' own
// fonts, as the conversion's passes found it (nil: they saw none).
type paintPlan struct {
	Sizes []int  // letter heights the client has no font of (fonts delta:pf<h>_<dy>)
	Ten   []int  // cell heights of title letters the client has no font of (fonts delta:pt<h>_<dy>)
	Chars string // Unicode page characters the letter sheets lack (in the wide labels' sheet)
	Obf   bool   // obfuscated text (fonts delta:po_<dy>)
}

// paintNeed collects a paintPlan while screens are laid out.
type paintNeed struct {
	sync.Mutex
	used  bool
	sizes map[int]int
	tens  map[int]int
	chars map[rune]bool
	obf   bool
	left  map[rune]*[256]int8 // a page's first inked column of 16 by cell, -1 empty
	uni   map[string]int      // paintUni by its characters
}

// How much of it a pack takes: every extra size is a set of fonts of its own, and every
// character of the pages is in the client's memory once per font.
const (
	paintSizesMax = 4
	paintTensMax  = 6
	paintCharsMax = 256
)

// paintPlan is the plan of what was seen so far.
func (lib *uiLib) paintPlan() *paintPlan {
	n := &lib.painted
	n.Lock()
	defer n.Unlock()
	if !n.used {
		return nil
	}
	p := &paintPlan{Obf: n.obf}
	p.Sizes = mostSeen(n.sizes, paintSizesMax)
	p.Ten = mostSeen(n.tens, paintTensMax)
	var chars []rune
	for r := range n.chars {
		chars = append(chars, r)
	}
	slices.Sort(chars)
	p.Chars = string(chars[:min(len(chars), paintCharsMax)])
	return p
}

// paintSizeWants counts the letter heights forms were drawn without (Input.PicWants) before
// those the conversion's own screens have.
func (lib *uiLib) paintSizeWants(wants []string) {
	n := &lib.painted
	n.Lock()
	defer n.Unlock()
	for _, w := range wants {
		kind, size, _ := strings.Cut(w, "|")
		h, err := strconv.Atoi(size)
		if err != nil || h < 3 || h > 48 {
			continue
		}
		switch kind {
		case "letters":
			if n.sizes == nil {
				n.sizes = map[int]int{}
			}
			n.sizes[h] += 1 << 20
		case "title":
			if n.tens == nil {
				n.tens = map[int]int{}
			}
			n.tens[h] += 1 << 20
		}
	}
}

// wantSize asks for a letter height with the next conversion (paintSizeWants).
func (a *DrawAtlas) wantSize(kind string, h int) {
	a.wantMu.Lock()
	if a.picWants == nil {
		a.picWants = map[string]bool{}
	}
	a.picWants[kind+"|"+strconv.Itoa(h)] = true
	a.wantMu.Unlock()
}

// mostSeen are the most seen heights, at most limit, in order, so the same packs make the same fonts.
func mostSeen(seen map[int]int, limit int) []int {
	var hs []int
	for h := range seen {
		hs = append(hs, h)
	}
	slices.SortFunc(hs, func(a, b int) int {
		if d := seen[b] - seen[a]; d != 0 {
			return d
		}
		return a - b
	})
	hs = hs[:min(len(hs), limit)]
	slices.Sort(hs)
	return hs
}

// fontFile reads a file of the font folder: the top pack's that has it, else the game's.
func (lib *uiLib) fontFile(name string) ([]byte, bool) {
	for i := len(lib.packSrc) - 1; i >= 0; i-- {
		if data, ok := lib.packSrc[i].File("font/" + name); ok {
			return data, true
		}
	}
	if lib.gameSrc != nil {
		if data, ok := lib.gameSrc.File("font/" + name); ok {
			return data, true
		}
	}
	return nil, false
}

// pageLeft is the first inked column, of 16, of a character in its Unicode page; drawn is false
// for an empty cell of a page that is there (the game draws nothing). Without the page it is
// the column most letters start in.
func (lib *uiLib) pageLeft(r rune) (left int, drawn bool) {
	page := r >> 8
	n := &lib.painted
	n.Lock()
	defer n.Unlock()
	cells, ok := n.left[page]
	if !ok {
		name := "glyph_" + strings.ToUpper(strconv.FormatInt(int64(page)|0x100, 16)[1:]) + ".png"
		if data, have := lib.fontFile(name); have {
			cells = inkColumns(data)
		}
		if n.left == nil {
			n.left = map[rune]*[256]int8{}
		}
		n.left[page] = cells
	}
	if cells == nil {
		return 1, true
	}
	c := cells[r&255]
	return int(c), c >= 0
}

// inkColumns is the first inked column of each cell of a 16 x 16 glyph sheet, in sixteenths of
// the cell, -1 for an empty one.
func inkColumns(data []byte) *[256]int8 {
	c, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width < 16 || c.Width > 4096 || c.Height != c.Width || c.Width%16 != 0 {
		return nil
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	img := toNRGBA(src)
	w := c.Width / 16
	out := &[256]int8{}
	for i := range out {
		at := image.Pt(i%16*w, i/16*w)
		out[i] = -1
		for x := range w {
			if inkWidth(img, image.Rect(at.X+x, at.Y, at.X+x+1, at.Y+w)) > 0 {
				out[i] = int8(x * 16 / w)
				break
			}
		}
	}
	return out
}

// paintMinAlpha: text fainter than this is left out. The client's text has no alpha, so what is
// fainter than opaque is darkened by it instead (its shadow keeps the alpha).
const paintMinAlpha = 13

// paintDrawn reports whether a code point is one to draw: packs end texts with unassigned ones
// as invisible markers, which the client would show as a box.
func paintDrawn(r rune) bool {
	return r > ' ' && r != 0xa0 && (r < 0x80 || unicode.Is(unicode.Co, r) || unicode.IsGraphic(r))
}

func scaledRGB(rgb uint32, a uint8) uint32 {
	if a >= 250 {
		return rgb
	}
	ch := func(s int) uint32 { return ((rgb >> s & 0xFF) * uint32(a) / 255) << s }
	return ch(16) | ch(8) | ch(0)
}

// paintShows reports whether a line at top (s drawn pixels a letter unit) is shown by the clip:
// a line cannot be cut, so it shows when only its last two rows would be, or less.
func paintShows(clip *[4]float64, top int, centre, s float64, ten bool) bool {
	if clip == nil {
		return true
	}
	from, to := float64(top), float64(top)+6*s
	if ten { // the title font's capitals are lower in their cell
		from, to = float64(top)+2.8*s, float64(top)+8.6*s
	}
	return from >= clip[1]-0.5 && to <= clip[3]+0.5 && centre >= clip[0] && centre <= clip[2]
}

// paintText puts the glyphs of a text op into the draw list.
func (lib *uiLib) paintText(dl *DrawList, p *paintList, op *paintOp) {
	if op.H <= 0 || len(op.G) == 0 {
		return
	}
	s := op.H / 8
	ten := strings.EqualFold(op.Face, "MinecraftTen")
	letters := faceOf(withFace(0, lib.letters))
	tall := letters != nil && letters.tall

	type textLine struct {
		y int
		l *paintLine
	}
	var lines []textLine
	var shadows, icons []DrawImage
	sized, title, chars, obf := 0, 0, []rune(nil), false
	known := math.Abs(op.H-6) <= 0.5 || math.Abs(op.H-8) <= 0.5 || math.Abs(op.H-12) <= 0.5
	for _, g := range op.G {
		if len(g) < 6 {
			continue
		}
		r, x, y, w, col, flags := rune(g[0]), g[1], g[2], g[3], uint32(g[4]), int(g[5])
		rgb, alpha := paintColour(&col)
		if alpha < paintMinAlpha || !paintDrawn(r) {
			continue
		}
		if flags&glyphIcon != 0 {
			// A picture of the pack's (or the game's) glyph sheets, at the quad's own place and
			// size, with the label's shadow.
			tex, cw, ch := lib.glyphCell(r)
			if tex == "" || cw < 1 || w < 1 {
				continue
			}
			h := math.Floor(w*float64(ch)/float64(cw) + 0.5)
			if c := op.Clip; c != nil && (min(x+w, c[2])-max(x, c[0]) < w*0.6 || min(y+h, c[3])-max(y, c[1]) < h*0.75) {
				continue
			}
			var tint uint32
			if alpha < 250 {
				tint = darkened(0, float64(alpha)/255)
			}
			icons = append(icons, picture(tex, x, y, w, h, tint))
			if op.Sh > 0 {
				d := math.Max(1, math.Floor(op.Sh+0.5))
				shadows = append(shadows, picture(tex, x+d, y+d, w, h, darkened(0, float64(alpha)/255*63/255)))
			}
			continue
		}
		pg := paintGlyph{r: r, x: x, ink: x, w: w, rgb: rgb, alpha: alpha, flags: flags, ten: ten && w > 10*s}
		top := y
		switch {
		case pg.ten:
		case flags&glyphFromPage != 0:
			left, drawn := lib.pageLeft(r)
			if !drawn {
				continue
			}
			pg.ink = x + float64(left)*w/16
		case tall:
			top = y + 3*s
		}
		row := int(math.Floor(top + 0.5))
		if !paintShows(op.Clip, row, pg.ink+2.5*s, s, pg.ten) {
			continue
		}
		if flags&glyphObfuscated != 0 {
			obf = true
		}
		if pg.ten {
			if c := tenCellOf(op.H); !known && c >= 4 && c <= 48 {
				title = c
			}
		} else {
			if h := int(math.Floor(op.H + 0.5)); !known && h > 2 && h <= 40 {
				sized = h
			}
			if flags&glyphFromPage != 0 && !glyphKnown(r) && !inSheet(withFace(textNormal, lib.letters), r) && !inSheet(withFace(textNormal, lib.uni), r) {
				chars = append(chars, r)
			}
		}
		i := len(lines) - 1
		for i >= 0 && abs(lines[i].y-row) > 1 {
			i--
		}
		if i < 0 {
			lines = append(lines, textLine{row, &paintLine{lib: lib, s: s, sh: op.Sh}})
			i = len(lines) - 1
		}
		lines[i].l.glyphs = append(lines[i].l.glyphs, pg)
	}

	add := func(ims []DrawImage) {
		for _, im := range ims {
			dl.Images = append(dl.Images, im)
			dl.Ops = append(dl.Ops, len(dl.Images)-1)
		}
	}
	add(shadows)
	left, right := math.MaxFloat64, -math.MaxFloat64
	for _, line := range lines {
		for _, g := range line.l.glyphs {
			left, right = min(left, g.ink), max(right, g.ink+6*s)
		}
	}
	for _, line := range lines {
		l := line.l
		from, to := math.MaxFloat64, -math.MaxFloat64
		text := make([]rune, len(l.glyphs))
		for i, g := range l.glyphs {
			from, to = min(from, g.ink), max(to, g.ink+6*s)
			text[i] = g.r
		}
		x := int(math.Floor(from))
		l.mid = (left+right)/2 - float64(x)
		for i := range l.glyphs {
			l.glyphs[i].x -= float64(x)
			l.glyphs[i].ink -= float64(x)
		}
		rgb := l.glyphs[0].rgb
		dl.Texts = append(dl.Texts, DrawText{X: x, Y: line.y, W: int(math.Ceil(to)) - x, Text: string(text),
			Color: [3]float64{float64(rgb>>16) / 255, float64(rgb>>8&255) / 255, float64(rgb&255) / 255}, Shadow: op.Sh > 0, paint: l})
		dl.Ops = append(dl.Ops, -len(dl.Texts))
	}
	add(icons)

	if len(lines) == 0 && len(icons) == 0 {
		return
	}
	n := &lib.painted
	n.Lock()
	defer n.Unlock()
	n.used = true
	n.obf = n.obf || obf
	if sized != 0 {
		if n.sizes == nil {
			n.sizes = map[int]int{}
		}
		n.sizes[sized]++
	}
	if title != 0 {
		if n.tens == nil {
			n.tens = map[int]int{}
		}
		n.tens[title]++
	}
	for _, r := range chars {
		if n.chars == nil {
			n.chars = map[rune]bool{}
		}
		n.chars[r] = true
	}
}

// paintTen is the number of the title letters as large as the game draws them (the face tenLabel
// uses is 85% of it): 10 units to the font's em, the baseline 9.84 under the cell's top.
func (lib *uiLib) paintTen() int { return lib.paintTenAt(0) }

// paintTenAt is the number of those letters in a cell of another height, 0 for the client's three.
func (lib *uiLib) paintTenAt(cell int) int {
	f := faceOf(withFace(0, lib.ten))
	if f == nil || f.ttf == nil {
		return lib.ten
	}
	data, key := f.ttf, "game size "
	if cell > 0 {
		key = "game cell " + strconv.Itoa(cell) + " "
	}
	return addFace(append([]byte(key), data...), func([]byte) *letterFace { return readTenAt(data, true, cell) })
}

// tenCellOf is the height of a title letter's cell in text h drawn pixels tall.
func tenCellOf(h float64) int { return int(math.Floor(h*tenCell/8 + 0.5)) }

// paintUni is the number of the wide labels' letters with the characters chars as well.
func (lib *uiLib) paintUni(chars string) int {
	if chars == "" {
		return lib.uni
	}
	n := &lib.painted
	n.Lock()
	id, ok := n.uni[chars]
	n.Unlock()
	if ok {
		return id
	}
	runes := append(uniRunes(), []rune(chars)...)
	pages := map[rune][]byte{}
	key := []byte("unicode pages " + chars)
	for _, r := range runes {
		p := r >> 8
		if _, ok := pages[p]; ok {
			continue
		}
		data, _ := lib.fontFile("glyph_" + strings.ToUpper(strconv.FormatInt(int64(p)|0x100, 16)[1:]) + ".png")
		pages[p] = data
		key = append(key, data...)
	}
	id = lib.uni
	if pages[0] != nil {
		id = addFace(key, func([]byte) *letterFace { return readUniLetters(runes, pages) })
	}
	n.Lock()
	defer n.Unlock()
	if n.uni == nil {
		n.uni = map[string]int{}
	}
	n.uni[chars] = id
	return id
}

// The fonts a glyph of a paint line can be drawn with.
const (
	fontLetters = iota // delta:ui/us/ul: the letter sheets at the client's three sizes
	fontUni            // delta:un: the Unicode pages' letters
	fontTen            // delta:ut/uv/uw
	fontSized          // delta:pf<h>_: the letter sheets at another height
	fontObf            // delta:po_: the letter sheets alone, for the client's obfuscation
	fontUnifont        // the client's unifont, on the nearest line
)

// paintFont is what a run of glyphs is drawn with.
type paintFont struct {
	kind  int
	size  int    // uiEmit.small
	sized string // the font's name up to its dy
	cell  int    // the height of a title font's cell, 0 the text size's
}

// The client's letter heights and the text sizes of them.
var paintHeights = [...]struct {
	h  float64
	ts int
}{{8, textNormal}, {6, textSmall}, {12, textLarge}}

func paintSizedFont(h int) string { return Namespace + ":pf" + strconv.Itoa(h) + "_" }

func paintTenFont(cell int) string { return Namespace + ":pt" + strconv.Itoa(cell) + "_" }

const paintObfFont = Namespace + ":po_"

// paintLetters reports whether the letter sheets of a sized or obfuscation font have r: they
// leave out the client's accented and non-Latin pictures (their memory, once per font).
func paintLetters(letters int, r rune) bool {
	if inSheet(withFace(textNormal, letters), r) {
		return true
	}
	return r > ' ' && r < 0x7f
}

// nearer reports whether a font of its own at distance d from a text's height is worth it over the
// client's at best: always when that one has the text squeezed (a height asked for, wantSize).
func nearer(d, best float64) bool { return d < best && (best > 0.5 || d < best-0.25) }

// paintEmits draws a line of the paint list: runs of one font, colour and style, with spaces
// between glyphs that are not where the client's advances would put them.
func (a *DrawAtlas) paintEmits(t DrawText, order int) []*uiEmit {
	l := t.paint
	if t.Text == "" || t.Y < 0 { // blanked under an open option list
		return nil
	}
	lib, plan := l.lib, a.paint
	H := 8 * l.s
	// The size: the list's, else the nearest there is, the line kept centred.
	h, ts, sized := 8.0, textNormal, ""
	best := math.MaxFloat64
	for _, c := range paintHeights {
		if d := math.Abs(c.h - H); d < best {
			h, ts, best = c.h, c.ts, d
		}
	}
	allTen := true
	for _, g := range l.glyphs {
		allTen = allTen && g.ten
	}
	if plan != nil && !allTen {
		for _, s := range plan.Sizes {
			if d := math.Abs(float64(s) - H); nearer(d, best) {
				h, ts, sized, best = float64(s), textNormal, paintSizedFont(s), d
			}
		}
	}
	title := 0
	if plan != nil && allTen && best > 0.5 {
		for _, c := range plan.Ten {
			if d := math.Abs(float64(c)*8/tenCell - H); nearer(d, best) {
				h, ts, title, best = float64(c)*8/tenCell, textNormal, c, d
			}
		}
	}
	k := 1.0
	if best > 0.5 {
		k = h / H
		if c := tenCellOf(H); allTen && c >= 4 && c <= 48 {
			a.wantSize("title", c)
		} else if c := int(math.Floor(H + 0.5)); !allTen && c > 2 && c <= 40 {
			a.wantSize("letters", c)
		}
	}
	uni, ten := lib.uni, lib.ten
	if plan != nil {
		uni = lib.paintUni(plan.Chars)
		ten = lib.paintTenAt(title)
	}
	lettersTS := withFace(ts, lib.letters)
	centre := 0.0
	top := t.Y
	if k != 1 {
		centre = l.mid // of all lines: they keep the edge they share
		top = max(0, t.Y+int(math.Floor((H-h)/2+0.5)))
	}
	at := func(x float64) float64 { return float64(t.X) + centre + (x-centre)*k }

	// font is the font a glyph is drawn with and its advance there.
	font := func(g paintGlyph) (f paintFont, r rune, adv, x float64) {
		r, x = g.r, at(g.ink)
		page := g.flags&glyphFromPage != 0
		unifont := func() (paintFont, rune, float64, float64) {
			// The client's unifont starts a glyph at its first inked column, its wide ranges at
			// the cell's edge.
			if page {
				switch unifontAdvance(r) {
				case 9:
					x = at(g.x)
				case 8:
					x = at(g.x + g.w/16)
				}
			}
			w, ok := uiUniWidths()[r]
			if !ok || glyphKnown(r) {
				w = unifontAdvance(r)
			}
			return paintFont{kind: fontUnifont}, r, float64(w), x
		}
		if g.flags&glyphObfuscated != 0 && plan != nil && plan.Obf && sized == "" && ts == textNormal && paintLetters(lib.letters, r) {
			return paintFont{kind: fontObf, size: lettersTS, sized: paintObfFont}, r, float64(runeAdvance(r, false, lettersTS)), x
		}
		if sized != "" {
			if !paintLetters(lib.letters, r) {
				return unifont()
			}
			w := runeAdvance(r, false, withFace(textNormal, lib.letters))
			return paintFont{kind: fontSized, sized: sized}, r, float64(int(0.5+float64(w-1)*h/8) + 1), x
		}
		if g.ten {
			if u := unicode.ToUpper(r); inSheet(withFace(ts, ten), u) {
				size := withFace(ts, ten)
				f := paintFont{kind: fontTen, size: size}
				if title != 0 {
					f.sized, f.cell = paintTenFont(title), title
				}
				return f, u, float64(runeAdvance(u, false, size)), x
			}
		}
		inUni := ts == textNormal && uni != 0 && inSheet(withFace(ts, uni), r)
		switch {
		case page && inUni:
		case glyphKnown(r) || inSheet(lettersTS, r):
			return paintFont{kind: fontLetters, size: lettersTS}, r, float64(runeAdvance(r, false, lettersTS)), x
		case inUni:
		default:
			return unifont()
		}
		size := withFace(ts, uni)
		return paintFont{kind: fontUni, size: size}, r, float64(runeAdvance(r, false, size)), x
	}

	// The Unicode pages' letters are drawn at the normal size only (delta:un). At another the
	// line is in the client's letters, which are wider, so each follows by its own advance; a
	// gap wider than a letter's (a space) is kept.
	if (ts != textNormal || sized != "") && uni != 0 && slices.ContainsFunc(l.glyphs, func(g paintGlyph) bool {
		return g.flags&glyphFromPage != 0 && !g.ten
	}) {
		moved := *l
		moved.glyphs = slices.Clone(l.glyphs)
		for i := 1; i < len(moved.glyphs); i++ {
			prev, g := l.glyphs[i-1], &moved.glyphs[i]
			_, _, adv, _ := font(prev)
			x := moved.glyphs[i-1].ink + adv/k
			if gap := g.ink - prev.ink - float64(runeAdvance(prev.r, false, withFace(textNormal, uni)))*l.s; gap > 2*l.s {
				x += gap
			}
			g.ink, g.x = x, x
		}
		l = &moved
	}

	type style struct {
		font   paintFont
		rgb    uint32
		shade  uint32 // the client's shadow_color, 0 none
		bold   bool
		italic bool
		obf    bool
	}
	var out []*uiEmit
	var cur *uiEmit
	var curStyle style
	cursor := 0.0 // where the client is after cur
	put := func(st style, r rune, x, adv float64, dy int) {
		extra := 0.0 // a bold glyph's, a space's too
		if st.bold {
			extra = 1
			if st.font.kind == fontUnifont {
				extra = 0.5
			}
		}
		want := int(math.Floor(x + 0.5))
		if cur != nil && st == curStyle {
			gap := want - int(math.Floor(cursor+0.5))
			space := runeAdvance(' ', st.bold, st.font.size)
			switch {
			case st.font.kind == fontSized:
				space = int(0.5+3*h/8) + 1 + int(extra)
			case st.font.kind == fontUnifont:
				space = 4 + int(extra)
			}
			// The move glyphs are in every font of a pack with paint list text; bold would widen
			// them and obfuscation swap them for letters.
			moves := !st.bold && !st.obf && (plan != nil || st.font.kind == fontUnifont || st.font.kind == fontLetters && ts == textNormal)
			switch {
			case gap == 0:
			case gap > 0 && gap%space == 0 && gap/space <= 3:
				cur.text += strings.Repeat(" ", gap/space)
			case moves:
				cur.text += spaces(gap)
			default:
				cur = nil
			}
			if cur != nil {
				cursor += float64(gap)
			}
		} else {
			cur = nil
		}
		if cur == nil {
			y, tall := top+dy, int(h+0.5)
			if st.font.kind == fontLetters && ts == textSmall && y > 0 {
				y-- // the small fonts sit a pixel lower
			}
			if st.font.kind == fontTen {
				tall = cmp.Or(st.font.cell, tenHeight(sizeOf(st.font.size)))
			}
			cur = &uiEmit{x: want, row: y / uiRow, dy: y % uiRow, bottom: (y + tall - 1) / uiRow, h: tall + 1, order: order,
				color: st.rgb, bold: st.bold, italic: st.italic, obf: st.obf, shade: st.shade, shadow: st.shade != 0,
				isText: true, minDY: -1, small: st.font.size, sized: st.font.sized}
			if st.font.sized != "" && cur.dy < 7-tall {
				// The client refuses an ascent over the height: a font lower than 7 pixels
				// draws from the line above.
				if cur.row > 0 {
					cur.row, cur.dy = cur.row-1, cur.dy+uiRow
				} else {
					cur.dy = 7 - tall
				}
			}
			if st.font.kind == fontUnifont {
				cur.row = (y + uiRow/2) / uiRow
				cur.dy, cur.bottom, cur.h, cur.font, cur.uni = 0, cur.row, uiRow, UIFont(0), true
			}
			curStyle, cursor = st, float64(want)
			out = append(out, cur)
		}
		cur.text += string(r)
		cursor += adv + extra
		cur.advance = int(math.Floor(cursor+0.5)) - cur.x
	}

	// A shadow further than the client's own pixel (large letters) is drawn as letters of its
	// own, all of them before the text; so is the second copy of bold letters that big.
	sh := l.sh * k
	ownShadow := sh >= 1.5
	passes := []bool{false}
	if ownShadow {
		passes = []bool{true, false}
	}
	for _, shadow := range passes {
		d := 0
		if shadow {
			d = int(math.Floor(sh + 0.5))
		}
		var again []func() // the second copies of bold letters
		for _, g := range l.glyphs {
			f, r, adv, x := font(g)
			st := style{font: f, rgb: scaledRGB(g.rgb, g.alpha), bold: g.flags&glyphBold != 0,
				italic: g.flags&glyphItalic != 0, obf: f.kind == fontObf}
			quarter := g.rgb >> 2 & 0x3F3F3F
			switch {
			case shadow:
				st.rgb = scaledRGB(quarter, g.alpha)
			case l.sh > 0 && !ownShadow:
				st.shade = uint32(g.alpha)<<24 | quarter
			}
			off := l.s * k // the second copy of a bold letter
			if g.flags&glyphFromPage != 0 {
				off /= 2
			}
			if st.bold && off >= 1.75 {
				st.bold = false
				second, x2 := st, x+float64(d)+math.Floor(off+0.5)
				again = append(again, func() { put(second, r, x2, adv, d) })
			}
			put(st, r, x+float64(d), adv, d)
		}
		cur = nil
		for _, f := range again {
			f()
		}
		cur = nil
	}
	return out
}

// writePaintFonts writes the fonts of paint list text beyond the drawn screens' own.
func (b *builder) writePaintFonts(plan *paintPlan) {
	var sheets []letterSheet
	for _, l := range b.letterRows() {
		if strings.HasPrefix(l.file, Namespace+":") || l.file == "minecraft:font/ascii.png" {
			sheets = append(sheets, l)
		}
	}
	write := func(name string, height, minDY int) {
		space := int(0.5+3*float64(height)/8) + 1
		for dy := minDY; dy <= uiMaxDY; dy++ {
			ps := []map[string]any{{"type": "space", "advances": moveAdvances(map[string]float64{" ": float64(space)})}}
			for _, l := range sheets {
				ps = append(ps, l.provider(height, 7-dy))
			}
			data, _ := json.Marshal(map[string]any{"providers": ps})
			b.files["assets/"+strings.Replace(name+strconv.Itoa(dy), ":", "/font/", 1)+".json"] = data
		}
	}
	for _, h := range plan.Sizes {
		write(paintSizedFont(h), h, uiMinDY(textLarge, h))
	}
	for _, c := range plan.Ten {
		f := faceOf(withFace(0, b.lib().paintTenAt(c)))
		if f == nil || !f.ten {
			continue
		}
		sheet := "font/title" + strconv.Itoa(c) + ".png"
		b.files["assets/"+Namespace+"/textures/"+sheet] = f.pngs[0]
		for dy := uiMinDY(textLarge, c); dy <= uiMaxDY; dy++ {
			data, _ := json.Marshal(map[string]any{"providers": []map[string]any{
				{"type": "space", "advances": moveAdvances(map[string]float64{" ": 4})},
				{"type": "bitmap", "file": Namespace + ":" + sheet, "height": c, "ascent": 7 - dy, "chars": f.rows}}})
			b.files["assets/"+strings.Replace(paintTenFont(c)+strconv.Itoa(dy), ":", "/font/", 1)+".json"] = data
		}
	}
	if plan.Obf {
		write(paintObfFont, 8, 0)
	}
}

// textSpaces are the advances of a text font's space provider: with paint list text the cursor
// moves too, for the glyphs inside a run that are not where the advances would put them.
func (a *DrawAtlas) textSpaces(space int) map[string]float64 {
	adv := map[string]float64{" ": float64(space)}
	if a != nil && a.paint != nil {
		return moveAdvances(adv)
	}
	return adv
}

// moveAdvances adds the cursor moves (spaces) to a space provider's advances.
func moveAdvances(adv map[string]float64) map[string]float64 {
	for i := 0; i < 10; i++ {
		adv[string(rune(spaceBase+i))] = float64(int(1) << i)
		adv[string(rune(spaceBase+16+i))] = -float64(int(1) << i)
	}
	return adv
}
