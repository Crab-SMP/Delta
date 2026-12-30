package javapack

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ezchr/delta/bedrockpack/jsonui"
)

// The layout helper's paint list: what its engine's own renderer would paint of a screen, asked
// for with "paint" in the layout request and given by a helper whose load reply names the
// feature "paint". Coordinates are GUI pixels of a canvas of W x H at GUI scale Gs, on the
// renderer's own whole pixels; colours are 0xAABBGGRR, alpha the final one.

// paintList is a layout reply's "paint".
type paintList struct {
	W, H  int
	Gs    float64    `json:"gs"`
	Tex   []paintTex `json:"tex"`
	Ops   []paintOp  `json:"ops"`
	NoTex []string   `json:"notex"`
}

// paintTex is a picture the ops name: [ref, file system, width, height] in texels.
type paintTex struct {
	Ref, FS string
	W, H    int
}

func (t *paintTex) UnmarshalJSON(b []byte) error {
	a := []any{&t.Ref, &t.FS, &t.W, &t.H}
	return json.Unmarshal(b, &a)
}

// The kinds of paint op.
const (
	paintQuad     = "q" // a part of a picture: D, S, Col, F, Clip, U
	paintText     = "t" // a label's glyphs: Face, Height, Shadow, G, Clip
	paintFill     = "f" // a solid rect: D, Col
	paintGradient = "g" // D, Col to Col2 along Dir ("x" or "y"), Clip
	paintOther    = "x" // a custom renderer with no recorded paint (R), D, Clip
)

// The bits of a quad's F.
const (
	quadBilinear = 1 << iota
	quadGray
)

// The bits of a glyph's flags.
const (
	glyphBold       = 1 << iota // the second copy is not listed
	glyphItalic                 //
	glyphFromPage               // from a unicode page, not the ascii sheet
	glyphIcon                   // a picture of a private-use page
	glyphObfuscated             // the code point is the text's own, not the random one shown
)

// paintOp is one operation, in paint order. Ops of one control (C, an index into the reply's
// controls) follow each other.
type paintOp struct {
	O    string      `json:"o"`
	C    int         `json:"c"`
	T    int         `json:"t"`    // quad: index into Tex
	D    [4]float64  `json:"d"`    // x, y, w, h before the clip
	S    [4]float64  `json:"s"`    // u, v, uw, vh in texels; a negative span flips
	Col  *uint32     `json:"col"`  // nil: white, opaque
	Col2 *uint32     `json:"col2"` //
	F    int         `json:"f"`
	Dir  string      `json:"dir"`
	Clip *[4]float64 `json:"clip"` // x0, y0, x1, y1, only when it cuts D
	U    []float64   `json:"u"`    // the quad without the control's clip: x, y, w, h, u, v, uw, vh
	Face string      `json:"face"` // text: the font face
	H    float64     `json:"h"`    // text: the letters' height in drawn pixels
	Sh   float64     `json:"sh"`   // text: the shadow's offset in drawn pixels, 0 none
	G    [][]float64 `json:"g"`    // text: [code point, x, y, w, colour, flags]
	R    string      `json:"r"`    // other: the renderer's name
}

// paintColour is an op's colour as 0xRRGGBB and its alpha.
func paintColour(c *uint32) (rgb uint32, alpha uint8) {
	if c == nil {
		return 0xFFFFFF, 255
	}
	v := *c
	return v&0xFF<<16 | v&0xFF00 | v>>16&0xFF, uint8(v >> 24)
}

// ---- the translator: paint ops to DrawList ----

// paintAsked reports whether screens are drawn from the paint list of a helper that has one;
// DELTA_JSONUI_PAINT=0 draws them from its control tree, to compare.
func paintAsked() bool { return os.Getenv("DELTA_JSONUI_PAINT") != "0" }

// paintWalk is what emit notes of a screen drawn from a paint list: which controls it reached
// (what it hides stays hidden) and whose entry in the draw order is whose.
type paintWalk struct {
	list    *paintList
	frame   *perlinFrame
	at      map[*jsonui.Control]int // a control's index in the helper's answer
	ops     map[int][]*paintOp
	noTex   map[string]bool
	reached map[int]*uiInst
	owner   map[int]*jsonui.Control // by the number of emit's own entries
}

func newPaintWalk(laid *perlinLaid) *paintWalk {
	w := &paintWalk{list: laid.frame.Paint, frame: laid.frame, at: map[*jsonui.Control]int{}, ops: map[int][]*paintOp{},
		noTex: map[string]bool{}, reached: map[int]*uiInst{}, owner: map[int]*jsonui.Control{}}
	for i, c := range laid.controls {
		w.at[c] = i
	}
	for i := range w.list.Ops {
		op := &w.list.Ops[i]
		w.ops[op.C] = append(w.ops[op.C], op)
	}
	for _, ref := range w.list.NoTex {
		w.noTex[paintKey(ref)] = true
	}
	return w
}

// paintKey is a picture as the helper names it, as Go's texture key.
func paintKey(ref string) string { return strings.ToLower(trimPicExt(ref)) }

// reach notes a control emit came to.
func (w *paintWalk) reach(n *uiInst) {
	if i, ok := w.at[n.ctl]; ok {
		w.reached[i] = n
	}
}

// painted reports whether the list has something of control n.
func (w *paintWalk) painted(n *uiInst) bool {
	i, ok := w.at[n.ctl]
	return ok && len(w.ops[i]) > 0
}

// own reports whether the picture of image control n is Go's to draw: the helper has nothing of
// it painted and no file for it (the client's own item and block textures).
func (w *paintWalk) own(lib *uiLib, n *uiInst, tex string) bool {
	i, ok := w.at[n.ctl]
	return !ok || len(w.ops[i]) == 0 && (lib.textures[tex] == nil || w.noTex[tex])
}

// paintMerge puts the paint list's ops and emit's own entries (extras: item pictures, slider
// step marks, scroll arrows) into the draw list in paint order.
func (b *uiBuild) paintMerge(out *DrawList, extras []uiDraw) {
	w := b.paint
	out.gs = w.list.Gs
	order := w.frame.Draws
	pos := map[int]int{}
	for i, c := range order {
		pos[c] = i
	}
	var loose []int // controls with ops the draw order does not name
	for c := range w.ops {
		if _, ok := pos[c]; !ok {
			loose = append(loose, c)
		}
	}
	sort.Ints(loose)
	order = append(append([]int{}, order...), loose...)
	for i, c := range loose {
		pos[c] = len(w.frame.Draws) + i
	}
	// Where emit's own entries go: with their control, a slider's marks under its box, the rest
	// (arrows) over everything.
	before := map[int][]int{}
	var last []int
	for _, e := range extras {
		ctl := w.owner[e.order]
		c, ok := w.at[ctl]
		p, drawn := pos[c]
		switch {
		case ok && drawn:
			before[p+1] = append(before[p+1], e.op)
		case ok && ctl.Type == "slider":
			p := w.sliderPlace(c, order)
			before[p] = append(before[p], e.op)
		default:
			last = append(last, e.op)
		}
	}
	if b.data != nil && b.data.GPU {
		out.gpu = &gpuList{paint: w.list, scale: 1}
	}
	for i := 0; i <= len(order); i++ {
		out.Ops = append(out.Ops, before[i]...)
		out.gpu.addOwn(before[i])
		if i == len(order) {
			break
		}
		if n := w.reached[order[i]]; n != nil {
			b.paintControl(out, n, w.ops[order[i]])
			out.gpu.add(w.ops[order[i]])
			b.lib.gpuSeen(w.list, w.ops[order[i]])
		}
	}
	out.Ops = append(out.Ops, last...)
	out.gpu.addOwn(last)
}

// sliderPlace is where in the draw order slider c's step marks go: before its box, else after
// the last of its parts.
func (w *paintWalk) sliderPlace(c int, order []int) int {
	end := len(order)
	for i, k := range order {
		box, mine := false, false
		for p := k; p >= 0 && p < len(w.frame.Controls); p = w.frame.Controls[p].P {
			box = box || w.frame.Controls[p].Type == "slider_box"
			if p == c {
				mine = true
				break
			}
			if w.frame.Controls[p].P >= p {
				break
			}
		}
		if mine {
			if box {
				return i
			}
			end = i + 1
		}
	}
	return end
}

// paintQuadGeo is a quad before and after the canvas clip: where it is (drawn pixels) and the
// part of the picture (Go's texels).
type paintQuadGeo struct {
	full, fsrc [4]float64 // without any clip
	vis, vsrc  [4]float64 // what shows
	col        *uint32
	f          int
}

func (q *paintQuadGeo) clipped() bool { return q.vis != q.full }

// paintControl draws one control's ops.
func (b *uiBuild) paintControl(out *DrawList, n *uiInst, ops []*paintOp) {
	p := b.paint.list
	for i := 0; i < len(ops); i++ {
		switch op := ops[i]; op.O {
		case paintQuad:
			j := i + 1
			for j < len(ops) && ops[j].O == paintQuad && ops[j].T == op.T {
				j++
			}
			b.paintQuads(out, ops[i:j])
			i = j - 1
		case paintText:
			b.lib.paintText(out, p, op)
		case paintFill:
			rgb, a := paintColour(op.Col)
			paintRect(out, "", op.D, rgb, a)
		case paintGradient:
			paintBands(out, op)
		}
	}
}

// cutRect is r cut to the canvas clip c (x0, y0, x1, y1); ok is false when nothing is left.
func cutRect(r [4]float64, c *[4]float64) ([4]float64, bool) {
	if c != nil {
		x0, y0 := math.Max(r[0], c[0]), math.Max(r[1], c[1])
		x1, y1 := math.Min(r[0]+r[2], c[2]), math.Min(r[1]+r[3], c[3])
		r = [4]float64{x0, y0, x1 - x0, y1 - y0}
	}
	return r, r[2] > 0 && r[3] > 0
}

// cutSource is the part of src shown in vis, a part of dst that shows src.
func cutSource(src, dst, vis [4]float64) [4]float64 {
	if vis == dst || dst[2] == 0 || dst[3] == 0 {
		return src
	}
	sx, sy := src[2]/dst[2], src[3]/dst[3]
	return [4]float64{src[0] + (vis[0]-dst[0])*sx, src[1] + (vis[1]-dst[1])*sy, vis[2] * sx, vis[3] * sy}
}

// paintQuads draws the quads of one control's picture.
func (b *uiBuild) paintQuads(out *DrawList, ops []*paintOp) {
	p := b.paint.list
	if ops[0].T < 0 || ops[0].T >= len(p.Tex) {
		return
	}
	info := p.Tex[ops[0].T]
	tex := paintKey(info.Ref)
	t := b.lib.textures[tex]
	var tw, th int
	if t != nil {
		var ok bool
		if tw, th, ok = (engineTextures{b.lib}).Size(tex); !ok {
			t = nil
		}
	}
	// Texels of the file the helper read, in the one Go reads.
	fx, fy := 1.0, 1.0
	if t != nil && info.W > 0 && info.H > 0 {
		fx, fy = float64(tw)/float64(info.W), float64(th)/float64(info.H)
	}
	var quads []paintQuadGeo
	bounds := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, op := range ops {
		q := paintQuadGeo{full: op.D, fsrc: op.S, col: op.Col, f: op.F}
		var shown bool
		if q.vis, shown = cutRect(op.D, op.Clip); !shown {
			continue
		}
		q.vsrc = cutSource(op.S, op.D, q.vis)
		if len(op.U) == 8 {
			q.full = [4]float64{op.U[0], op.U[1], op.U[2], op.U[3]}
			q.fsrc = [4]float64{op.U[4], op.U[5], op.U[6], op.U[7]}
		}
		for _, s := range []*[4]float64{&q.fsrc, &q.vsrc} {
			s[0], s[1], s[2], s[3] = s[0]*fx, s[1]*fy, s[2]*fx, s[3]*fy
		}
		bounds[0], bounds[1] = math.Min(bounds[0], q.vis[0]), math.Min(bounds[1], q.vis[1])
		bounds[2], bounds[3] = math.Max(bounds[2], q.vis[0]+q.vis[2]), math.Max(bounds[3], q.vis[1]+q.vis[3])
		quads = append(quads, q)
	}
	if len(quads) == 0 || paintAlpha(quads[0].col) < 7 {
		return // one tint a control: too faint to see
	}
	if len(quads) > 1 && bounds[0] <= 0 && bounds[1] <= 0 && bounds[2] >= uiCanvasW && bounds[3] >= uiCanvasH {
		return // a backdrop in parts (uiDropBackdrops has the whole ones)
	}
	if t == nil {
		b.paintClientPicture(out, tex, quads)
		return
	}
	// A nine-slice is drawn as one, also when the clip cuts its top or bottom (a row in a
	// scrolling panel); a cut across is drawn part by part.
	if key, rect, ok := b.paintNine(tex, t, tw, th, quads); ok && bounds[0] == rect[0] && bounds[2] == rect[0]+rect[2] {
		im := picture(key, rect[0], bounds[1], rect[2], bounds[3]-bounds[1], paintTint(paintRGB(quads[0].col)))
		// A part of the frame (rows a scrolling panel hides are not in the list) has glyphs
		// once a form asked for it; the whole frame, closed, stands in until then.
		if t.isNine && strings.Contains(key, "#c") {
			whole := im
			whole.Tex = tex
			im.cut, im.whole = true, &whole
		}
		if top, bottom := round(bounds[1]-rect[1]), round(rect[1]+rect[3]-bounds[3]); top > 0 || bottom > 0 {
			im = b.lib.cutFrame(im, max(0, top), max(0, bottom))
		}
		out.add(im)
		return
	}
	// Parts of a slice or of tiles, and pictures of one colour, are bars of colour where the
	// colour does not change along the way they are stretched: any size, no glyphs of their own.
	// (A picture of one colour is a small one: a big picture is not read to find out.)
	bars := len(quads) > 1 || t.isNine
	var flat *paintPix
	if bars || tw*th <= 64*64 {
		flat = b.lib.paintPixels(tex)
		bars = bars || flat != nil && flat.uniform
	}
	for i := range quads {
		q := &quads[i]
		if bars && flat != nil && paintBars(out, tex, flat.img, q) {
			continue
		}
		b.paintPicture(out, tex, t, tw, th, q)
	}
}

// add appends a picture to the draw order.
func (dl *DrawList) add(im DrawImage) {
	if im.W <= 0 || im.H <= 0 {
		return
	}
	dl.Ops = append(dl.Ops, len(dl.Images))
	dl.Images = append(dl.Images, im)
}

// paintTint is a tint for DrawImage (0: none).
func paintTint(rgb uint32) uint32 {
	switch rgb {
	case 0xFFFFFF:
		return 0
	case 0:
		return 0x010101 // black: 0 means none
	}
	return rgb
}

// paintClientPicture draws an item or block texture of the client's own the helper has a file
// of: the glyph darkened for its alpha, when most of it shows.
func (b *uiBuild) paintClientPicture(out *DrawList, tex string, quads []paintQuadGeo) {
	if !strings.HasPrefix(tex, "textures/items/") && !strings.HasPrefix(tex, "textures/blocks/") {
		out.miss("texture " + tex)
		return
	}
	for i := range quads {
		q := &quads[i]
		rgb, alpha := paintColour(q.col)
		if alpha < 13 || q.vis[2]*q.vis[3] < 0.6*q.full[2]*q.full[3] {
			continue
		}
		tint := paintTint(rgb)
		if alpha < 249 {
			tint = darkened(tint, float64(alpha)/255)
		}
		out.add(picture(tex, q.full[0], q.full[1], q.full[2], q.full[3], tint))
	}
}

// paintSteps are the picture variant steps a quad's flags and alpha take, after the others.
func paintSteps(key string, f int, alpha uint8) string {
	if f&quadGray != 0 {
		key = variantKey(key, "g")
	}
	if a := float64(alpha) / 255; a < 0.975 {
		key = variantKey(key, fmt.Sprintf("a%d", int(math.Round(a*20))*5))
	}
	return key
}

// paintCrop is the key of the part src of a tw x th texture, mirrored when a span is negative.
func paintCrop(key string, tw, th int, src [4]float64) string {
	flip := 0
	if src[2] < 0 {
		src[0], src[2], flip = src[0]+src[2], -src[2], flip|1
	}
	if src[3] < 0 {
		src[1], src[3], flip = src[1]+src[3], -src[3], flip|2
	}
	fw, fh := float64(tw), float64(th)
	if src[0] > 0.01 || src[1] > 0.01 || src[0]+src[2] < fw-0.01 || src[1]+src[3] < fh-0.01 {
		x0, y0 := max(0, src[0]/fw), max(0, src[1]/fh)
		step := cropStep(tw, th, min(x0, float64(tw-1)/fw), min(y0, float64(th-1)/fh), (src[0]+src[2])/fw, (src[1]+src[3])/fh)
		key = variantKey(key, step)
	}
	if flip != 0 {
		key = variantKey(key, "m"+strconv.Itoa(flip))
	}
	return key
}

// paintPicture draws a quad as a picture's glyphs. A quad the clip cuts is its own part of the
// picture; until that has glyphs the uncut quad stands in when most of it shows.
func (b *uiBuild) paintPicture(out *DrawList, tex string, t *uiTexture, tw, th int, q *paintQuadGeo) {
	rgb, alpha := paintColour(q.col)
	one := func(src, dst [4]float64) DrawImage {
		key := paintCrop(tex, tw, th, src)
		if t.isNine {
			key = variantKey(key, "n0,0,0,0") // this part as it is, not sliced again
		}
		return picture(paintSteps(key, q.f, alpha), dst[0], dst[1], dst[2], dst[3], paintTint(rgb))
	}
	im := one(q.vsrc, q.vis)
	if q.clipped() {
		if whole := one(q.fsrc, q.full); whole.Tex != im.Tex || whole.W != im.W || whole.H != im.H {
			im.cut = true
			if q.vis[2]*q.vis[3] >= 0.6*q.full[2]*q.full[3] {
				im.whole = &whole
			}
		}
	}
	out.add(im)
}

// paintNine recognizes the quads of a nine-slice and gives it as the picture the glyphs of
// nine-slices draw (caps and bars, any size): its key and its rect before any clip. Borders,
// base_size, uv and clip_ratio are what the quads show.
func (b *uiBuild) paintNine(tex string, t *uiTexture, tw, th int, quads []paintQuadGeo) (string, [4]float64, bool) {
	var none [4]float64
	if len(quads) < 2 || len(quads) > 9 {
		return "", none, false
	}
	var xs, ys []float64
	right, bottom := math.Inf(-1), math.Inf(-1)
	for _, q := range quads {
		if q.f != quads[0].f || paintAlpha(q.col) != paintAlpha(quads[0].col) || paintRGB(q.col) != paintRGB(quads[0].col) {
			return "", none, false
		}
		xs, ys = append(xs, q.full[0]), append(ys, q.full[1])
		right, bottom = math.Max(right, q.full[0]+q.full[2]), math.Max(bottom, q.full[1]+q.full[3])
	}
	// The cells' left and top edges and the frame's far ones: the rasterizer rounds every part's
	// size on its own, so a part may end a pixel past where the next one starts.
	xs, ys = append(xs, right), append(ys, bottom)
	slices.Sort(xs)
	slices.Sort(ys)
	xs, ys = slices.Compact(xs), slices.Compact(ys)
	nx, ny := len(xs)-1, len(ys)-1
	if nx < 1 || ny < 1 || nx > 3 || ny > 3 || nx*ny != len(quads) {
		return "", none, false
	}
	// The source span of every column and row.
	var cols, rows [3][2]float64
	var haveC, haveR [3]bool
	grid := map[[2]int]bool{}
	for _, q := range quads {
		i, j := slices.Index(xs, q.full[0]), slices.Index(ys, q.full[1])
		if i < 0 || j < 0 || i >= nx || j >= ny || math.Abs(xs[i+1]-q.full[0]-q.full[2]) > 1 || math.Abs(ys[j+1]-q.full[1]-q.full[3]) > 1 || grid[[2]int{i, j}] {
			return "", none, false
		}
		grid[[2]int{i, j}] = true
		c, r := [2]float64{q.fsrc[0], q.fsrc[2]}, [2]float64{q.fsrc[1], q.fsrc[3]}
		if c[1] <= 0 || r[1] <= 0 || haveC[i] && cols[i] != c || haveR[j] && rows[j] != r {
			return "", none, false
		}
		cols[i], haveC[i], rows[j], haveR[j] = c, true, r, true
	}
	whole := func(v float64) bool { return math.Abs(v-math.Round(v)) < 0.01 }
	for _, sp := range append(cols[:nx:nx], rows[:ny]...) {
		if !whole(sp[0]) || !whole(sp[1]) {
			return "", none, false
		}
	}
	u0, v0 := int(math.Round(cols[0][0])), int(math.Round(rows[0][0]))
	u1, v1 := int(math.Round(cols[nx-1][0]+cols[nx-1][1])), int(math.Round(rows[ny-1][0]+rows[ny-1][1]))
	if u0 < 0 || v0 < 0 || u1 > tw || v1 > th || u1 <= u0 || v1 <= v0 {
		return "", none, false
	}
	// The texture's own borders in texels of the part shown.
	var std [4]int
	based := t.isNine && hasBase(t.base, tw, th)
	if t.isNine {
		std = t.nine
		if based {
			std = [4]int{round(float64(std[0]) * float64(u1-u0) / t.base[0]), round(float64(std[1]) * float64(v1-v0) / t.base[1]),
				round(float64(std[2]) * float64(u1-u0) / t.base[0]), round(float64(std[3]) * float64(v1-v0) / t.base[1])}
		}
	}
	// The parts must lie side by side in the texture (else they are tiles), but for the two
	// borders of a frame as small as they are, whose middle is not drawn.
	joined := func(spans [][2]float64, lo, hi int) bool {
		for i := 1; i < len(spans); i++ {
			gap := spans[i][0] - (spans[i-1][0] + spans[i-1][1])
			borders := len(spans) == 2 && lo > 0 && hi > 0 && round(spans[0][1]) == lo && round(spans[1][1]) == hi
			if math.Abs(gap) > 0.01 && !(borders && gap > 0) {
				return false
			}
		}
		return true
	}
	if !joined(cols[:nx], std[0], std[2]) || !joined(rows[:ny], std[1], std[3]) {
		return "", none, false
	}
	// Which of the cells are borders: with three, the outer two; with fewer, those as wide as
	// the texture's own.
	borders := func(spans [][2]float64, at []float64, lo, hi int) (a, z int, da, dz float64, ok bool) {
		size := func(i int) int { return int(math.Round(spans[i][1])) }
		first, last := false, false
		switch len(spans) {
		case 3:
			first, last = true, true
		case 2:
			switch {
			case lo > 0 && hi > 0 && size(0) == lo && size(1) == hi:
				first, last = true, true
			case lo > 0 && size(0) == lo && (hi == 0 || size(1) != hi):
				first = true
			case hi > 0 && size(1) == hi && (lo == 0 || size(0) != lo):
				last = true
			default:
				return 0, 0, 0, 0, false
			}
		}
		if first {
			a, da = size(0), at[1]-at[0]
		}
		if last {
			z, dz = size(len(spans)-1), at[len(at)-1]-at[len(at)-2]
		}
		return a, z, da, dz, true
	}
	l, r, dl, dr, ok1 := borders(cols[:nx], xs, std[0], std[2])
	top, bot, dt, db, ok2 := borders(rows[:ny], ys, std[1], std[3])
	if !ok1 || !ok2 || l+r+top+bot == 0 {
		return "", none, false
	}
	// One scale from texels to drawn pixels for all borders (the paint's own without base_size).
	src := [4]int{l, top, r, bot}
	dst := [4]float64{dl, dt, dr, db}
	fits := func(f float64) bool {
		for i, s := range src {
			if s > 0 && math.Abs(float64(s)*f-dst[i]) > 1.01 {
				return false
			}
		}
		return true
	}
	f := b.paint.list.Gs
	if !fits(f) {
		var sum, of float64
		for i, s := range src {
			sum, of = sum+dst[i], of+float64(s)
		}
		if f = sum / of; !fits(f) {
			return "", none, false
		}
	}
	pct := round(f * 100)
	if pct < 10 || pct > 400 {
		return "", none, false
	}
	key := tex
	if u0 > 0 || v0 > 0 || u1 < tw || v1 < th {
		key = variantKey(key, fmt.Sprintf("c%d,%d,%d,%d", u0, v0, u1, v1))
	}
	if !t.isNine || src != std {
		key = variantKey(key, fmt.Sprintf("n%d,%d,%d,%d", l, top, r, bot))
		if based {
			key = variantKey(key, "b0,0") // these are the texels already
		}
	}
	_, alpha := paintColour(quads[0].col)
	key = paintSteps(key, quads[0].f, alpha)
	if pct != 100 {
		key = variantKey(key, "s"+strconv.Itoa(pct))
	}
	return key, [4]float64{xs[0], ys[0], xs[nx] - xs[0], ys[ny] - ys[0]}, true
}

func paintRGB(c *uint32) uint32  { rgb, _ := paintColour(c); return rgb }
func paintAlpha(c *uint32) uint8 { _, a := paintColour(c); return a }

// paintPix is a texture's pixels as the translator reads them.
type paintPix struct {
	img     *image.NRGBA
	uniform bool
}

// paintPixels are a texture's pixels, kept; nil when it cannot be read or is big.
func (lib *uiLib) paintPixels(key string) *paintPix {
	if v, ok := lib.paintPix.Load(key); ok {
		p, _ := v.(*paintPix)
		return p
	}
	var p *paintPix
	if t := lib.textures[key]; t != nil {
		if img := t.decodeUpTo(256); img != nil {
			p = &paintPix{img, uniform(img)}
		}
	}
	lib.paintPix.Store(key, p)
	return p
}

// paintFillMark is in the texture name of a DrawImage that is a rect of one colour: the picture
// it comes from, the mark and the alpha (0 to 255); Tint is the colour.
const paintFillMark = "\x00fill"

// paintRect adds a rect of one colour.
func paintRect(out *DrawList, tex string, d [4]float64, rgb uint32, alpha uint8) {
	if alpha == 0 || d[2] <= 0 || d[3] <= 0 {
		return
	}
	out.add(picture(tex+paintFillMark+strconv.Itoa(int(alpha)), d[0], d[1], d[2], d[3], paintTint(rgb)))
}

// fillOf reads a fill's alpha from a DrawImage's texture name.
func fillOf(tex string) (uint8, bool) {
	_, a, ok := strings.Cut(tex, paintFillMark)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(a)
	return uint8(n), err == nil
}

// pictureOf is the texture a DrawImage shows a part of.
func pictureOf(tex string) string {
	tex, _, _ = strings.Cut(tex, paintFillMark)
	return baseOf(tex)
}

// paintBarsMax is how many bars one quad may take before its own glyphs are the better way.
const paintBarsMax = 64

// paintBars draws a quad as rects of one colour when the part of the picture it shows does not
// change across or does not change down (sampled as the helper's renderer does, at the middle of
// each drawn pixel); false when it does both.
func paintBars(out *DrawList, tex string, img *image.NRGBA, q *paintQuadGeo) bool {
	x, y, w, h := pixels(q.vis[0], q.vis[1], q.vis[2], q.vis[3])
	if w <= 0 || h <= 0 || w > 4*uiCanvasW || h > 4*uiCanvasH {
		return w <= 0 || h <= 0
	}
	// The texel of every drawn pixel, across or down, as runs of the same one.
	type run struct{ at, n, texel int }
	runs := func(n int, u, uw float64, size int) []run {
		lo := max(0, int(math.Floor(math.Min(u, u+uw)+1e-4)))
		hi := min(size, int(math.Ceil(math.Max(u, u+uw)-1e-4))) - 1
		var out []run
		for i := range n {
			t := max(0, min(size-1, max(lo, min(hi, int(math.Floor(u+(float64(i)+0.5)/float64(n)*uw))))))
			if k := len(out); k > 0 && out[k-1].texel == t {
				out[k-1].n++
				continue
			}
			out = append(out, run{i, 1, t})
		}
		return out
	}
	b := img.Bounds()
	xs := runs(w, q.vsrc[0], q.vsrc[2], b.Dx())
	ys := runs(h, q.vsrc[1], q.vsrc[3], b.Dy())
	if len(xs)*len(ys) > 1<<16 {
		return false
	}
	at := func(i, j int) color.NRGBA {
		c := img.NRGBAAt(xs[i].texel, ys[j].texel)
		if c.A == 0 {
			return color.NRGBA{}
		}
		return c
	}
	sameAcross, sameDown := true, true
	for j := range ys {
		for i := range xs {
			sameAcross = sameAcross && at(i, j) == at(0, j)
			sameDown = sameDown && at(i, j) == at(i, 0)
		}
	}
	if !sameAcross && !sameDown {
		return false
	}
	rgb, alpha := paintColour(q.col)
	type bar struct {
		at, n int
		c     color.NRGBA
	}
	var bs []bar
	line := func(n int, r func(int) run, c func(int) color.NRGBA) {
		for k := range n {
			if m := len(bs); m > 0 && bs[m-1].c == c(k) {
				bs[m-1].n += r(k).n
				continue
			}
			bs = append(bs, bar{r(k).at, r(k).n, c(k)})
		}
	}
	if sameAcross {
		line(len(ys), func(j int) run { return ys[j] }, func(j int) color.NRGBA { return at(0, j) })
	} else {
		line(len(xs), func(i int) run { return xs[i] }, func(i int) color.NRGBA { return at(i, 0) })
	}
	if len(bs) > paintBarsMax {
		return false
	}
	for _, s := range bs {
		r, g, bl := s.c.R, s.c.G, s.c.B
		if q.f&quadGray != 0 {
			l := uint8(math.Round(0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)))
			r, g, bl = l, l, l
		}
		d := [4]float64{float64(x), float64(y + s.at), float64(w), float64(s.n)}
		if !sameAcross {
			d = [4]float64{float64(x + s.at), float64(y), float64(s.n), float64(h)}
		}
		paintRect(out, tex, d, tintColor(uint32(r)<<16|uint32(g)<<8|uint32(bl), rgb), uint8((int(s.c.A)*int(alpha)+127)/255))
	}
	return true
}

// gradientBands is how many bars a gradient is drawn as at most.
const gradientBands = 16

// paintBands draws a gradient as bars, each the colour at its middle.
func paintBands(out *DrawList, op *paintOp) {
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
	from, size := op.D[axis], op.D[axis+2]
	if size <= 0 {
		return
	}
	start, end := vis[axis], vis[axis]+vis[axis+2]
	n := min(gradientBands, max(1, int(end-start)))
	for k := range n {
		lo := start + math.Round(float64(k)*(end-start)/float64(n))
		hi := start + math.Round(float64(k+1)*(end-start)/float64(n))
		if hi <= lo {
			continue
		}
		t := ((lo+hi)/2 - from) / size
		mix := func(a, b uint32) uint32 { return uint32(math.Round(float64(a) + (float64(b)-float64(a))*t)) }
		rgb := mix(c0>>16&255, c1>>16&255)<<16 | mix(c0>>8&255, c1>>8&255)<<8 | mix(c0&255, c1&255)
		d := vis
		d[axis], d[axis+2] = lo, hi-lo
		paintRect(out, "", d, rgb, uint8(mix(uint32(a0), uint32(a1))))
	}
}
