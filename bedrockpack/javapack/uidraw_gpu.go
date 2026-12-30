package javapack

import (
	"math"
	"os"
	"strconv"
	"strings"
	"unicode"
)

// Menus placed by the client's text shader (GPU menus). A dialog's body is text, and text alone
// can only put a glyph on whole pixels at the size its font has, so uidraw_compile.go needs
// glyphs cut for every size and place a menu was seen to use. Here every picture is one glyph at
// its own size, and the pack's text shader (gpushader.go) moves and stretches it: the menu is the
// layout helper's paint list, quad by quad, on the first line of the body.
//
// A glyph has height 0 and advance 1, so the client makes a quad of no size at the pen, twice:
// once in the text's colour and once, a pixel right and down, in shadow_color. The first has the
// colour gpuMarker and is hidden; the second's colour is 32 free bits, the payload. Where it goes
// is in its position:
//
//	x: the real x - 2048*yi, yi = (y - the line's y)*4 + gpuBase. The pen's position is a float
//	   that keeps quarter pixels up to 2^22, so 0 < yi < 2048.
//	y: the font's ascent 7 - 8192*mode, which says how the payload is read.
//
//	mode 0  a glyph of the client's own fonts: only moved; payload its colour
//	mode 1  picture: alpha, width and height in quarter pixels (8, 12, 12 bits)
//	mode 2  letter: the side of its square cell (gpuSide) and its colour (8, 24 bits)
//	mode 3  tinted picture: a colour of gpuTint, width and height
//	mode 4  italic letter: as mode 2, slanted an eighth to the right at the top
//
// The pen moves with space glyphs of quarter pixels (gpuMove). One nearly clear glyph of normal
// size stands on the line: the client drops a line whose glyphs are all off the screen.

// GPUMenus reports whether packs are made with the fonts of shader-placed menus
// (DELTA_GPU_MENUS=1).
func GPUMenus() bool { return os.Getenv("DELTA_GPU_MENUS") == "1" }

// gpuShaderHook writes the text shaders that place the glyphs (gpushader.go), over the HUD
// overlay's when the pack has those.
var gpuShaderHook func(b *builder)

// GPU reports whether the pack can draw menus with the text shader.
func (a *DrawAtlas) GPU() bool { return a != nil && a.gpu != nil }

const (
	gpuBase   = 64       // yi of the line's top
	gpuMarker = 0x000FFF // the colour of a quad that is not drawn
	gpuYMax   = 2047     // the largest yi
	gpuYMin   = 9        // the smallest: the shader takes what is left of x -16384

	gpuClient  = 0
	gpuPicture = 1
	gpuLetter  = 2
	gpuTinted  = 3
	gpuItalic  = 4

	// gpuCell is the largest side of a glyph: the client's glyph pages are 256 pixels.
	gpuCell = 254
)

// The fonts. gpuFont has the space glyphs, the letters and every picture; the same glyphs are in
// gpuFont3 (small pictures) and gpuFont4 (letters) for their modes; gpuFontObf has letters alone,
// for the client to pick among; the icon fonts are the ones of icons.go again, "delta:g" in front.
const (
	gpuFont     = Namespace + ":g"
	gpuFont3    = Namespace + ":g3"
	gpuFont4    = Namespace + ":g4"
	gpuFontObf  = Namespace + ":go"
	gpuClientsF = "minecraft:default"

	gpuDot   = 0xE01F // the nearly clear glyph
	gpuSteps = 0xE020 // the space glyphs of quarter pixels: 16 for every power of 16
	gpuRunes = 0xE100 // the pictures' first
)

func gpuAscent(mode int) int { return 7 - 8192*mode }

// gpuIconFont is one of icons.go's fonts as the menus have it.
func gpuIconFont(font string) string {
	return Namespace + ":g" + strings.TrimPrefix(font, Namespace+":")
}

// gpuMove is a cursor move of q quarter pixels: digits of -7..8 to the base 16, a space glyph
// each. The moves left come first, so that the pen never passes the place it goes to (the client
// would break the line there).
func gpuMove(q int) string {
	sign := 1
	if q < 0 {
		sign, q = -1, -q
	}
	var left, right strings.Builder
	for k := 0; q > 0; k++ {
		d := q & 15
		q >>= 4
		if d > 8 && k < 6 {
			d -= 16
			q++
		}
		if k == 6 && q > 0 { // past any screen
			d, q = 15, 0
		}
		for ; d != 0; d -= max(-8, min(8, d)) {
			if s := max(-8, min(8, d)); s*sign > 0 {
				right.WriteRune(rune(gpuSteps + 16*k + s*sign - 1))
			} else {
				left.WriteRune(rune(gpuSteps + 16*k + 7 - s*sign))
			}
		}
	}
	return left.String() + right.String()
}

// gpuAdvances are the advances of the space glyphs: those of spaces and of gpuMove.
func gpuAdvances() map[string]float64 {
	adv := moveAdvances(map[string]float64{})
	for k, v := 0, 0.25; k <= 6; k, v = k+1, v*16 {
		for d := 1; d <= 8; d++ {
			adv[string(rune(gpuSteps+16*k+d-1))] = v * float64(d)
			adv[string(rune(gpuSteps+16*k+7+d))] = -v * float64(d)
		}
	}
	return adv
}

// gpuSide is the side of a letter's cell as its payload's 8 bits: eighths of a pixel up to 24,
// halves up to 55.5.
func gpuSide(px float64) uint32 {
	if px < 24 {
		return uint32(max(1, round(px*8)))
	}
	return uint32(min(255, 192+round((px-24)*2)))
}

// gpuTint is the entry of mode 3's colours nearest to rgb: 6 steps a channel, then 40 greys.
func gpuTint(rgb uint32) uint32 {
	r, g, b := int(rgb>>16&255), int(rgb>>8&255), int(rgb&255)
	six := func(v int) int { return (v + 25) / 51 }
	dist := func(x, y, z int) int { return (x-r)*(x-r) + (y-g)*(y-g) + (z-b)*(z-b) }
	grey := round(float64(r+g+b) / 3 * 39 / 255)
	v := round(float64(grey) * 255 / 39)
	if dist(v, v, v) < dist(six(r)*51, six(g)*51, six(b)*51) {
		return uint32(216 + grey)
	}
	return uint32(six(r)*36 + six(g)*6 + six(b))
}

// gpuList is what a DrawList keeps for the shader's way: the helper's paint list and what emit
// adds to it, in paint order.
type gpuList struct {
	paint *paintList
	items []gpuItem
	scale float64
}

// gpuItem is a control's ops, or (ops nil) an entry of the DrawList's own order.
type gpuItem struct {
	ops []*paintOp
	own int
}

func (l *gpuList) add(ops []*paintOp) {
	if l != nil && len(ops) > 0 {
		l.items = append(l.items, gpuItem{ops: ops})
	}
}

func (l *gpuList) addOwn(ops []int) {
	if l != nil {
		for _, op := range ops {
			l.items = append(l.items, gpuItem{own: op})
		}
	}
}

// layoutGPU lays a form out for the shader's way: as the game does, at one scale, and then made
// as large as the room is (nothing in it has a size of its own to keep). nil when the screen has
// no paint list or is not drawn: LayoutForm's way then.
func (lib *uiLib) layoutGPU(d *DrawData) *DrawList {
	dl, ok := lib.layoutAt(d, 1)
	if !ok || dl.gpu == nil || dl.W <= 0 || dl.H <= 0 {
		return nil
	}
	w, h := float64(dl.W), float64(dl.H)
	sc := math.Min(1.5, math.Min(OriginalWidth/w, OriginalHeight/h))
	if d.Small {
		sc = math.Min(1, math.Min(SmallWidth/w, SmallHeight/h))
		if sc < smallMinScale { // too tall: as wide as fits, and it scrolls
			sc = math.Min(smallMinScale, SmallWidth/w)
		}
	}
	// In twelfths: at a GUI scale of 3 or 4 a third or a quarter of these is a whole pixel.
	sc = math.Max(0.5, math.Floor(sc*12+1e-6)/12)
	if sc == 1 {
		return dl
	}
	out := *dl
	g := *dl.gpu
	g.scale, out.gpu = sc, &g
	out.W, out.H = int(math.Ceil(w*sc)), int(math.Ceil(h*sc))
	out.Hits = make([]DrawHit, len(dl.Hits))
	for i, h := range dl.Hits {
		h.X, h.Y, h.W, h.H = pixels(float64(h.X)*sc, float64(h.Y)*sc, float64(h.W)*sc, float64(h.H)*sc)
		out.Hits[i] = h
	}
	return &out
}

// gpuClientRun is a letter of the client's own font: where the pen has to be for it, in quarter
// pixels, and how far it goes on, in pixels.
type gpuClientRun struct {
	run         DrawRun
	at, advance int
}

// gpuEnc makes the line of a screen.
type gpuEnc struct {
	a       *DrawAtlas
	g       *gpuAtlas
	lib     *uiLib
	paint   *paintList
	sc      float64
	x0, y0  float64 // where the screen's part of the canvas starts
	cursor  int     // the pen, quarter pixels from the line's start
	out     []DrawRun
	last    []gpuClientRun // the client's own letters: after everything, their advances are the client's
	missing map[string]bool
	c       *Compiled
}

// compileGPU is Compile for a screen laid out by layoutGPU.
func (a *DrawAtlas) compileGPU(dl *DrawList) *Compiled {
	c := &Compiled{Width: dl.W, Hits: dl.Hits, GPU: true}
	rows := max(1, (dl.H+uiRow-1)/uiRow)
	for row := range rows {
		runs := a.line(row, dl.W, nil, dl.Hits)
		for i := range runs {
			runs[i].Font = gpuFont // spaces are in every font of these
		}
		c.Lines = append(c.Lines, runs)
	}
	e := &gpuEnc{a: a, g: a.gpu, lib: a.uiLib(), paint: dl.gpu.paint, sc: dl.gpu.scale, x0: float64(dl.X0), y0: float64(dl.Y0), c: c,
		missing: map[string]bool{}}
	// The line is as wide as the others already: its glyphs are drawn from there and end there.
	end := (dl.W + 1) * 4
	e.out = append(e.out, DrawRun{Text: gpuMove(-end) + string(rune(gpuDot)), Font: gpuFont, Color: 0xFFFFFF, Click: -1})
	e.cursor = 2 * 4
	drop := e.backdrops(dl)
	for i, it := range dl.gpu.items {
		switch {
		case drop[i]:
		case it.ops != nil:
			e.control(it.ops)
		case it.own >= 0:
			e.ownPicture(dl.Images[it.own])
		default:
			e.ownText(dl.Texts[-1-it.own])
		}
	}
	for _, l := range e.last {
		e.push(DrawRun{Text: gpuMove(l.at - e.cursor), Font: gpuFont, Color: gpuMarker, Click: -1})
		e.push(l.run)
		e.cursor = l.at + 4*l.advance
	}
	e.push(DrawRun{Text: gpuMove(end - e.cursor), Font: gpuFont, Color: gpuMarker, Click: -1})
	c.Lines[0] = append(c.Lines[0], e.out...)
	return c
}

// backdrops are the items that cover the whole canvas (uiDropBackdrops): the dialog is over the
// game already. Not when there is nothing else.
func (e *gpuEnc) backdrops(dl *DrawList) map[int]bool {
	out, n := map[int]bool{}, 0
	for i, it := range dl.gpu.items {
		if it.ops == nil {
			continue
		}
		n++
		b := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
		pictures := true
		for _, op := range it.ops {
			vis, ok := cutRect(op.D, op.Clip)
			pictures = pictures && op.O != paintText
			if ok {
				b[0], b[1] = math.Min(b[0], vis[0]), math.Min(b[1], vis[1])
				b[2], b[3] = math.Max(b[2], vis[0]+vis[2]), math.Max(b[3], vis[1]+vis[3])
			}
		}
		if pictures && b[0] <= 0 && b[1] <= 0 && b[2] >= uiCanvasW && b[3] >= uiCanvasH {
			out[i] = true
		}
	}
	if len(out) == n {
		return nil
	}
	return out
}

func (e *gpuEnc) push(r DrawRun) {
	if r.Text == "" {
		return
	}
	if n := len(e.out); n > 0 {
		if p := &e.out[n-1]; p.Font == r.Font && p.Color == r.Color && p.Shadow == r.Shadow && p.Shade == r.Shade &&
			p.Obfuscated == r.Obfuscated && p.Click == r.Click {
			p.Text += r.Text
			return
		}
	}
	e.out = append(e.out, r)
}

// quarter puts a place of the paint list's canvas on the screen's quarter pixels.
func (e *gpuEnc) quarter(x, y float64) (int, int) {
	return round((x - e.x0) * e.sc * 4), round((y - e.y0) * e.sc * 4)
}

// glyph draws one glyph with its quad's corner at x, y (quarter pixels of the screen).
func (e *gpuEnc) glyph(font string, r rune, x, y int, payload uint32) {
	yi := y + gpuBase
	if r == 0 || payload == 0 || yi < gpuYMin || yi > gpuYMax || x < 0 || x >= 2048*4 {
		return
	}
	at := x - 2048*4*yi
	run := DrawRun{Text: gpuMove(at-e.cursor) + string(r), Font: font, Color: gpuMarker, Shadow: true, Shade: payload, Click: -1}
	switch font {
	case gpuFont, gpuFont3, gpuFont4:
	case gpuFontObf: // its spaces would be picked for letters
		run.Text, run.Obfuscated = string(r), true
		fallthrough
	default:
		move := gpuMove(at - e.cursor)
		if n := len(e.out); n > 0 && !e.out[n-1].Obfuscated && strings.HasPrefix(e.out[n-1].Font, gpuFont) && len(e.out[n-1].Font) <= len(gpuFont3) {
			e.out[n-1].Text += move
		} else {
			e.push(DrawRun{Text: move, Font: gpuFont, Color: gpuMarker, Click: -1})
		}
		run.Text = string(r)
	}
	e.cursor = at + 4
	e.push(run)
}

// box draws a glyph of a picture in a box of the canvas, by its edges: neighbours meet.
func (e *gpuEnc) box(font string, r rune, x0, y0, x1, y1 float64, high uint32) {
	ax, ay := e.quarter(x0, y0)
	bx, by := e.quarter(x1, y1)
	if x1-x0 < 1e-6 || y1-y0 < 1e-6 {
		return
	}
	bx, by = max(bx, ax+1), max(by, ay+1) // thinner than a quarter is still a line
	if ax < 0 || bx-ax > 4095 || by-ay > 4095 {
		return
	}
	e.glyph(font, r, ax, ay, high<<24|uint32(bx-ax)<<12|uint32(by-ay))
}

// solid draws a rect of one colour.
func (e *gpuEnc) solid(d [4]float64, rgb uint32, alpha uint8) {
	if alpha == 0 || d[2] <= 0 || d[3] <= 0 {
		return
	}
	for _, l := range e.g.solids(rgb, alpha) {
		e.box(gpuFont, l.r, d[0], d[1], d[0]+d[2], d[1]+d[3], uint32(l.alpha))
	}
}

// control draws one control's ops.
func (e *gpuEnc) control(ops []*paintOp) {
	for _, op := range ops {
		switch op.O {
		case paintQuad:
			e.quad(op)
		case paintText:
			e.text(op)
		case paintFill:
			rgb, a := paintColour(op.Col)
			if d, ok := cutRect(op.D, op.Clip); ok {
				e.solid(d, rgb, a)
			}
		case paintGradient:
			e.gradient(op)
		}
	}
}

// gpuBands is how many rects a gradient is at most.
const gpuBands = 32

func (e *gpuEnc) gradient(op *paintOp) {
	vis, ok := cutRect(op.D, op.Clip)
	if !ok {
		return
	}
	c0, a0 := paintColour(op.Col)
	c1, a1 := paintColour(op.Col2)
	axis := 1
	if op.Dir == "x" {
		axis = 0
	}
	n := min(gpuBands, max(1, int(vis[axis+2])))
	for k := range n {
		d := vis
		d[axis], d[axis+2] = vis[axis]+vis[axis+2]*float64(k)/float64(n), vis[axis+2]/float64(n)
		t := (d[axis] + d[axis+2]/2 - op.D[axis]) / op.D[axis+2]
		mix := func(a, b uint32) uint32 { return uint32(math.Round(float64(a) + (float64(b)-float64(a))*t)) }
		e.solid(d, mix(c0>>16&255, c1>>16&255)<<16|mix(c0>>8&255, c1>>8&255)<<8|mix(c0&255, c1&255), uint8(mix(uint32(a0), uint32(a1))))
	}
}

// miss notes a picture the pack has no glyph of.
func (e *gpuEnc) miss(tex string, w, h float64) {
	e.a.wantPic(DrawImage{Tex: tex, W: max(1, round(w)), H: max(1, round(h))})
	if !e.missing[tex] {
		e.missing[tex] = true
		e.c.Missing = append(e.c.Missing, tex)
	}
}

// quad draws a part of a picture.
func (e *gpuEnc) quad(op *paintOp) {
	if op.T < 0 || op.T >= len(e.paint.Tex) {
		return
	}
	info := e.paint.Tex[op.T]
	vis, ok := cutRect(op.D, op.Clip)
	rgb, alpha := paintColour(op.Col)
	if !ok || alpha < 7 || info.W <= 0 || info.H <= 0 {
		return
	}
	src := cutSource(op.S, op.D, vis)
	e.picture(paintKey(info.Ref), src, float64(info.W), float64(info.H), vis, rgb, alpha, op.F&quadGray != 0)
}

// picture draws the part src of a picture w x h texels large in the box d.
func (e *gpuEnc) picture(key string, src [4]float64, w, h float64, d [4]float64, rgb uint32, alpha uint8, gray bool) {
	t := e.g.Tex[key]
	if t == nil {
		e.icon(key, src, w, h, d, rgb, alpha)
		return
	}
	if t.One {
		c := t.Colour
		if gray {
			c = grayed(c)
		}
		if a := (t.Alpha*int(alpha) + 127) / 255; a > 0 {
			e.solid(d, tintColor(c, rgb), uint8(a))
		}
		return
	}
	fx, fy := float64(t.W)/w, float64(t.H)/h
	src = [4]float64{src[0] * fx, src[1] * fy, src[2] * fx, src[3] * fy}
	font, high := gpuFont, uint32(alpha)
	if gray || rgb != 0xFFFFFF {
		if v := e.g.Tex[gpuVariant(key, rgb, gray)]; v != nil {
			t = v
		} else {
			// A colour first seen now: exact when the part is simple, else the nearest of mode 3's,
			// which has no alpha: a faint picture stays faint and white.
			e.a.wantPic(DrawImage{Tex: gpuVariant(key, rgb, gray), W: 1, H: 1})
			if e.pixels(key, t, src, d, rgb, alpha, gray, gpuTintRects) {
				return
			}
			if rgb != 0xFFFFFF && t.Small && alpha > 200 {
				font, high = gpuFont3, gpuTint(rgb)
			}
		}
	}
	ps, ok := t.pieces(src, d)
	if !ok {
		if e.pixels(key, t, src, d, rgb, alpha, gray, gpuPixelRects) {
			return
		}
		ps = t.nearest(src, d)
	}
	for _, p := range ps {
		e.box(font, p.r, p.x0, p.y0, p.x1, p.y1, high)
	}
}

func grayed(c uint32) uint32 {
	l := uint32(math.Round(0.299*float64(c>>16&255) + 0.587*float64(c>>8&255) + 0.114*float64(c&255)))
	return l<<16 | l<<8 | l
}

// icon draws a picture that is the client's own (an item), or one of the packs' the menus' glyphs
// do not have: its form icon.
func (e *gpuEnc) icon(key string, src [4]float64, w, h float64, d [4]float64, rgb uint32, alpha uint8) {
	font, r, ok := "", rune(0), false
	if e.a.icons {
		if font, r, ok = vanillaIcon(iconKey(key + ".png")); !ok {
			if r, ok = e.a.formIcons[iconKey(key+".png")]; ok {
				font = IconFont
				e.a.wantPic(DrawImage{Tex: key, W: max(1, round(d[2])), H: max(1, round(d[3]))})
			}
		}
	}
	if !ok {
		e.miss(key, d[2], d[3])
		return
	}
	// The glyph is the whole picture: where that would be, when most of it shows.
	if src[2] > 0 && src[3] > 0 && (src[2] < w-0.01 || src[3] < h-0.01) {
		if src[2]*src[3] < 0.6*w*h {
			return
		}
		sx, sy := d[2]/src[2], d[3]/src[3]
		d = [4]float64{d[0] - src[0]*sx, d[1] - src[1]*sy, w * sx, h * sy}
	}
	if rgb != 0xFFFFFF { // these have no tint: a darkened one is a faded one
		alpha = uint8(max(1, int(alpha)*int(max(rgb>>16&255, rgb>>8&255, rgb&255))/255))
	}
	e.box(gpuIconFont(font), r, d[0], d[1], d[0]+d[2], d[1]+d[3], uint32(alpha))
}

// ownPicture draws a picture emit put in the draw order itself (item pictures, a slider's marks).
func (e *gpuEnc) ownPicture(im DrawImage) {
	if im.W <= 0 || im.H <= 0 {
		return
	}
	d := im.at
	d[0], d[1], d[2], d[3] = d[0]+e.x0, d[1]+e.y0, math.Max(d[2], 0.25), math.Max(d[3], 0.25)
	rgb := uint32(0xFFFFFF)
	if im.Tint != 0 {
		rgb = im.Tint
	}
	key := baseOf(im.Tex)
	src, w, h := [4]float64{0, 0, 1, 1}, 1.0, 1.0
	if t := e.g.Tex[key]; t != nil {
		w, h = float64(t.FW), float64(t.FH)
		src = [4]float64{0, 0, w, h}
		for _, step := range strings.Split(im.Tex, "#")[1:] {
			var v [4]float64
			fs := strings.Split(strings.TrimPrefix(step, "c"), ",")
			if step[0] != 'c' || len(fs) != 4 {
				continue
			}
			for i, f := range fs {
				v[i], _ = strconv.ParseFloat(f, 64)
			}
			src = [4]float64{v[0], v[1], v[2] - v[0], v[3] - v[1]}
		}
	}
	e.picture(key, src, w, h, d, rgb, 255, false)
}

// ownText draws a text emit put in the draw order itself (a scrolling panel's arrows).
func (e *gpuEnc) ownText(t DrawText) {
	x, y := float64(t.X)+e.x0, float64(t.Y)+e.y0
	base := uint32(t.Color[0]*255+0.5)<<16 | uint32(t.Color[1]*255+0.5)<<8 | uint32(t.Color[2]*255+0.5)
	op := &paintOp{O: paintText, H: 8}
	if t.Shadow {
		op.Sh = 1
	}
	for _, run := range textRuns(t.Text, base) {
		c := run.Color
		col := float64(0xFF000000 | c&255<<16 | c&0xFF00 | c>>16&255)
		for _, r := range run.Text {
			flags := 0.0
			if _, ok := e.g.Page[r]; ok && !e.g.letter(r) {
				flags = glyphFromPage
			}
			gy := y
			if e.g.Tall && flags == 0 {
				gy -= 3 // the renderer's place of a cell that starts above its letter
			}
			op.G = append(op.G, []float64{float64(r), x, gy, 8, col, flags})
			x += float64(runeAdvance(r, run.Bold, textNormal))
		}
	}
	e.text(op)
}

// text draws a label's glyphs: the shadows first.
func (e *gpuEnc) text(op *paintOp) {
	if op.H <= 0 {
		return
	}
	if op.Sh > 0 {
		for _, g := range op.G {
			e.letter(op, g, true)
		}
	}
	for _, g := range op.G {
		e.letter(op, g, false)
	}
}

// letter draws a glyph of a label, or its shadow.
func (e *gpuEnc) letter(op *paintOp, g []float64, shadow bool) {
	if len(g) < 6 {
		return
	}
	s := op.H / 8
	r, x, y, w, col, flags := rune(g[0]), g[1], g[2], g[3], uint32(g[4]), int(g[5])
	rgb, alpha := paintColour(&col)
	if alpha < paintMinAlpha || !paintDrawn(r) {
		return
	}
	if shadow {
		x, y, rgb = x+op.Sh, y+op.Sh, rgb>>2&0x3F3F3F
	}
	if flags&glyphIcon != 0 {
		ic, ok := e.g.Icons[r>>8]
		if !ok || ic.W < 1 || w <= 0 {
			return
		}
		d := [4]float64{x, y, w, w * float64(ic.H) / float64(ic.W)}
		vis, ok := cutRect(d, op.Clip)
		if !ok || ic.R[r&255] == 0 {
			return
		}
		font, high := gpuFont, uint32(alpha)
		if shadow {
			if font, high = gpuFont3, gpuTint(0x3F3F3F); !ic.Small {
				return
			}
		}
		if vis != d {
			if shadow {
				rgb = 0x3F3F3F
			} else {
				rgb = 0xFFFFFF
			}
			at := [4]float64{float64(int(r&15) * ic.FW), float64(int(r>>4&15) * ic.FH), float64(ic.FW), float64(ic.FH)}
			e.cutCell(e.lib.gpuPixels(gpuPageKey(r>>8)), at, d, vis, rgb, alpha)
			return
		}
		e.box(font, ic.R[r&255], d[0], d[1], d[0]+d[2], d[1]+d[3], high)
		return
	}
	rgb = scaledRGB(rgb, alpha)
	c, ok := e.g.cell(r, x, y, w, s, e.sc, strings.EqualFold(op.Face, "MinecraftTen"), flags)
	if !ok {
		e.clientLetter(op, r, x, y, w, s, rgb)
		return
	}
	d := [4]float64{c.x, c.y, c.side, c.side}
	copies := 1
	off := s
	if flags&glyphBold != 0 {
		copies = 2
		if flags&glyphFromPage != 0 {
			off = s / 2
		}
	}
	for i := range copies {
		if i == 1 {
			d[0] += off
		}
		vis, ok := cutRect(d, op.Clip)
		if !ok {
			continue
		}
		if vis != d {
			// Cut: the pixels that show, each a rect of its colour.
			if img, at := e.lib.gpuLetter(e.g, c); img != nil {
				e.cutCell(img, at, d, vis, rgb, 255)
				continue
			}
			if !paintShows(op.Clip, round(y), x+2.5*s, s, c.kind == gpuTen) {
				continue
			}
		}
		font, dx := gpuFont, 0.0
		if flags&glyphItalic != 0 && c.kind != gpuTen && c.kind != gpuPaged {
			font = gpuFont4
			if c.kind == gpuTall { // slanted about the letter, which starts lower in its cell
				dx = -0.125 * s
			}
		}
		if flags&glyphObfuscated != 0 && c.kind == gpuPlain {
			font = gpuFontObf
		}
		qx, qy := e.quarter(d[0]+dx, d[1])
		e.glyph(font, c.r, qx, qy, gpuSide(c.side*e.sc)<<24|rgb)
	}
}

// clientLetter draws a character no sheet of the pack has with the client's own font.
func (e *gpuEnc) clientLetter(op *paintOp, r rune, x, y, w, s float64, rgb uint32) {
	if c := op.Clip; c != nil && (y+w/2 < c[1] || y+w/2 > c[3] || x+w/2 < c[0] || x+w/2 > c[2]) || unicode.Is(unicode.Co, r) {
		return
	}
	e.a.wantPage(int(r >> 8))
	// Its letters are 8 pixels tall whatever the text's are: on the same middle.
	qx, qy := e.quarter(x, y+w/2)
	qy -= 16
	yi := qy + gpuBase
	if yi < gpuYMin || yi > gpuYMax || qx < 0 {
		return
	}
	if !glyphKnown(r) { // the shadow of unifont's letters stands half a pixel off, the shader takes one
		qx, yi = qx+2, yi+2
	}
	e.last = append(e.last, gpuClientRun{DrawRun{Text: string(r), Font: gpuClientsF, Color: gpuMarker, Shadow: true, Shade: 0xFF000000 | rgb, Click: -1},
		qx - 2048*4*yi, gpuClientAdvance(r)})
}

// gpuClientAdvance is a letter's advance in the client's own font.
func gpuClientAdvance(r rune) int {
	if glyphKnown(r) {
		return runeAdvance(r, false, textNormal)
	}
	if adv, ok := uiUniWidths()[r]; ok {
		return adv
	}
	return unifontAdvance(r)
}
