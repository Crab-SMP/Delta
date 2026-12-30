package javapack

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The pack's side of shader-placed menus (uidraw_gpu.go): every picture a menu can draw once, in
// the parts the renderer draws it in, and the letters' sheets once. What a part first seen when a
// form is drawn needs beyond those are the strips of one texel (gpuTex.pieces).

// gpuNeed is what the conversion's passes saw screens draw.
type gpuNeed struct {
	sync.Mutex
	rects   map[string]map[gpuKey]bool // parts of pictures, in texels of the file
	tints   map[string]map[string]bool // the variants (gpuVariant) they were drawn as
	colours map[uint32]bool
	pages   map[rune]bool // Unicode pages, icons' too
}

// gpuSeen notes what a paint list draws.
func (lib *uiLib) gpuSeen(p *paintList, ops []*paintOp) {
	n := lib.gpuNeed
	if n == nil {
		return
	}
	n.Lock()
	defer n.Unlock()
	if n.rects == nil {
		n.rects, n.tints = map[string]map[gpuKey]bool{}, map[string]map[string]bool{}
		n.colours, n.pages = map[uint32]bool{}, map[rune]bool{}
	}
	for _, op := range ops {
		rgb, _ := paintColour(op.Col)
		switch op.O {
		case paintFill:
			n.colours[rgb] = true
		case paintGradient:
			to, _ := paintColour(op.Col2)
			n.colours[rgb], n.colours[to] = true, true
		case paintText:
			for _, g := range op.G {
				if len(g) > 5 && int(g[5])&(glyphFromPage|glyphIcon) != 0 {
					n.pages[rune(g[0])>>8] = true
				}
			}
		case paintQuad:
			if op.T < 0 || op.T >= len(p.Tex) {
				continue
			}
			info := p.Tex[op.T]
			key := paintKey(info.Ref)
			w, h, ok := (engineTextures{lib}).Size(key)
			if !ok || info.W <= 0 || info.H <= 0 {
				continue
			}
			src := op.S
			if len(op.U) == 8 {
				src = [4]float64{op.U[4], op.U[5], op.U[6], op.U[7]}
			}
			fx, fy := float64(w)/float64(info.W), float64(h)/float64(info.H)
			if n.rects[key] == nil {
				n.rects[key], n.tints[key] = map[gpuKey]bool{}, map[string]bool{}
			}
			if k := gpuRect([4]float64{src[0] * fx, src[1] * fy, src[2] * fx, src[3] * fy}); len(n.rects[key]) < 200 && k[2] != 0 && k[3] != 0 {
				n.rects[key][k] = true
			}
			if gray := op.F&quadGray != 0; gray || rgb != 0xFFFFFF {
				n.tints[key][gpuVariant(key, rgb, gray)] = true
			}
			n.colours[rgb] = true
		}
	}
}

// How large pictures are made: at their own size, up to gpuSeenMax a side (four glyphs). The ones
// a form may name (of the folders screens take pictures from) are made as large as gpuRoom texels
// for all of them allow, of gpuOtherMax; the game's own, which a server's form names as well,
// gpuGameMax.
const (
	gpuSeenMax = 1016
	gpuGameMax = 64
	gpuRoom    = 12 << 20
	// gpuStripMax is how many glyphs of one texel's strips a pack has at most.
	gpuStripMax = 24000
	// gpuSmall is the largest side of the glyphs that are in gpuFont3 as well.
	gpuSmall = 64
)

var gpuOtherMax = []int{gpuSeenMax, 762, 508, gpuCell}

// gpuFrames are the sizes of parts the screens' definitions name: uv_size, and the frames of
// flip books (a step as wide or as high as the frame).
type gpuFrames struct {
	uv    map[[2]int]bool
	books map[[2]int]bool // step, frames
}

func (lib *uiLib) gpuFrames() gpuFrames {
	f := gpuFrames{map[[2]int]bool{}, map[[2]int]bool{}}
	num := func(v any) int {
		n, _ := v.(float64)
		return int(n)
	}
	var scan func(v any)
	scan = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, x := range t {
				if l, ok := x.([]any); ok && len(l) == 2 && strings.Contains(k, "uv_size") && num(l[0]) > 0 && num(l[1]) > 0 {
					f.uv[[2]int{num(l[0]), num(l[1])}] = true
				}
				scan(x)
			}
			if n, step := num(t["frame_count"]), num(t["frame_step"]); n > 1 && step > 0 {
				f.books[[2]int{step, n}] = true
			}
		case []any:
			for _, x := range t {
				scan(x)
			}
		}
	}
	for _, d := range lib.defs {
		raw, _ := json.Marshal(d)
		var v any
		if json.Unmarshal(raw, &v) == nil {
			scan(v)
		}
	}
	return f
}

// parts are the frames a picture of this size starts with, nil when it is no strip of frames.
func (f gpuFrames) parts(w, h int) map[gpuKey]bool {
	out := map[gpuKey]bool{}
	add := func(fw, fh int) {
		for y := 0; y+fh <= h && y < 4*fh; y += fh {
			out[gpuKey{0, int32(y) * 16, int32(fw) * 16, int32(fh) * 16}] = true
		}
	}
	for s := range f.uv {
		if (s[0] < w || s[1] < h) && w%s[0] == 0 && h%s[1] == 0 && max(s[0], s[1]) >= 16 {
			add(s[0], s[1])
		}
	}
	if len(out) == 0 {
		for b := range f.books {
			if b[0]*b[1] == w {
				add(b[0], h)
			} else if b[0]*b[1] == h {
				add(w, b[0])
			}
		}
	}
	return out
}

// gpuSheets collects the pictures' glyphs.
type gpuSheets struct {
	ab    atlasBuilder
	same  map[[32]byte]rune
	count int
}

// add is the glyph of a picture, 0 when nothing in it shows.
func (s *gpuSheets) add(img *image.NRGBA) rune {
	if opaqueWidth(img) == 0 {
		return 0
	}
	var size [8]byte
	binary.LittleEndian.PutUint32(size[:], uint32(img.Bounds().Dx()))
	binary.LittleEndian.PutUint32(size[4:], uint32(img.Bounds().Dy()))
	h := sha256.New()
	h.Write(size[:])
	h.Write(img.Pix)
	var k [32]byte
	h.Sum(k[:0])
	if r, ok := s.same[k]; ok {
		return r
	}
	r := s.ab.rune()
	s.same[k] = r
	sz := [2]int{img.Bounds().Dx(), img.Bounds().Dy()}
	s.ab.glyphs[sz] = append(s.ab.glyphs[sz], &uiGlyph{img: img, r: r})
	s.count++
	return r
}

// part is the picture of a part: a pixel a texel, more when its edges are inside texels.
func (k gpuKey) part(img *image.NRGBA) *image.NRGBA {
	x, w, fx := k.span(0)
	y, h, fy := k.span(1)
	size := func(from, n int32) int {
		for f := int32(1); f <= 8; f++ {
			in := func(v int32) bool { r := v * f % 16; return r <= f/2 || r >= 16-f/2 }
			if px := (n*f + 8) / 16; in(from) && in(from+n) && px > 0 && px <= gpuCell {
				return int(px)
			}
		}
		return int(max(1, min(gpuCell, n/4)))
	}
	pw, ph := size(x, w), size(y, h)
	out := image.NewNRGBA(image.Rect(0, 0, pw, ph))
	b := img.Bounds()
	for j := range ph {
		for i := range pw {
			u := (float64(x) + (float64(i)+0.5)/float64(pw)*float64(w)) / 16
			v := (float64(y) + (float64(j)+0.5)/float64(ph)*float64(h)) / 16
			at := image.Pt(i, j)
			if fx {
				at.X = pw - 1 - i
			}
			if fy {
				at.Y = ph - 1 - j
			}
			out.SetNRGBA(at.X, at.Y, img.NRGBAAt(max(0, min(b.Dx()-1, int(math.Floor(u)))), max(0, min(b.Dy()-1, int(math.Floor(v))))))
		}
	}
	return out
}

// gpuMade is a picture ready for its glyphs.
type gpuMade struct {
	t      *gpuTex
	rects  []gpuKey
	parts  []*image.NRGBA
	strips []gpuStrip
	tints  map[string][]*image.NRGBA // by variant, for rects
}

type gpuStrip struct {
	at    [2]int32
	rows  bool
	parts []*image.NRGBA
}

// gpuPrepare cuts a picture into the parts of it screens draw. most is the side it is made at at
// most; rects the parts seen (none: the whole).
func gpuPrepare(t *uiTexture, img *image.NRGBA, rects map[gpuKey]bool, variants map[string]bool, most int, strips bool) *gpuMade {
	fw, fh := img.Bounds().Dx(), img.Bounds().Dy()
	m := &gpuMade{t: &gpuTex{W: fw, H: fh, FW: fw, FH: fh, Rects: map[gpuKey]rune{}}}
	if uniform(img) {
		c := img.NRGBAAt(0, 0)
		m.t.One, m.t.Colour, m.t.Alpha = true, uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B), int(c.A)
		return m
	}
	whole := gpuKey{0, 0, int32(fw) * 16, int32(fh) * 16}
	// A long strip of frames of which the screens draw some is those frames.
	frames := len(rects) > 0 && !rects[whole] && max(fw, fh) > gpuCell
	f := 1.0
	if side := max(fw, fh); side > most && !frames {
		f = float64(most) / float64(side)
		m.t.W, m.t.H = max(1, round(float64(fw)*f)), max(1, round(float64(fh)*f))
		img = shrink(img, m.t.W, m.t.H)
	}
	w, h := int32(m.t.W)*16, int32(m.t.H)*16
	want := map[gpuKey]bool{}
	if !frames {
		want[gpuKey{0, 0, w, h}] = true
	}
	for k := range rects {
		if f != 1 {
			fx, fy := float64(m.t.W)/float64(fw), float64(m.t.H)/float64(fh)
			k = gpuRect([4]float64{float64(k[0]) / 16 * fx, float64(k[1]) / 16 * fy, float64(k[2]) / 16 * fx, float64(k[3]) / 16 * fy})
			// gpuRect takes a mirrored part from its other end.
			if k[2] < 0 {
				k[0] -= k[2]
			}
			if k[3] < 0 {
				k[1] -= k[3]
			}
		}
		if k[2] != 0 && k[3] != 0 {
			want[k] = true
		}
	}
	if t.isNine {
		l, tp, r, bt := float64(t.nine[0])*f, float64(t.nine[1])*f, float64(t.nine[2])*f, float64(t.nine[3])*f
		if hasBase(t.base, fw, fh) {
			l, r = l*float64(fw)/t.base[0], r*float64(fw)/t.base[0]
			tp, bt = tp*float64(fh)/t.base[1], bt*float64(fh)/t.base[1]
		}
		xs, ys := []int32{0, gpu16(l), w - gpu16(r), w}, []int32{0, gpu16(tp), h - gpu16(bt), h}
		for i := range 3 {
			for j := range 3 {
				if k := (gpuKey{xs[i], ys[j], xs[i+1] - xs[i], ys[j+1] - ys[j]}); k[2] > 0 && k[3] > 0 {
					want[k] = true
				}
			}
		}
	}
	order := slices.SortedFunc(maps.Keys(want), func(a, b gpuKey) int { return slices.Compare(a[:], b[:]) })
	// Parts too large for a glyph are cut at lines of their own.
	line := func(set *[]int32, from, size int32) {
		for v := from + gpuCell*16; v < from+size; v += gpuCell * 16 {
			if !slices.Contains(*set, v) {
				*set = append(*set, v)
			}
		}
	}
	for _, k := range order {
		x, n, _ := k.span(0)
		line(&m.t.X, x, n)
		y, n, _ := k.span(1)
		line(&m.t.Y, y, n)
	}
	slices.Sort(m.t.X)
	slices.Sort(m.t.Y)
	m.t.Small = true
	have := map[gpuKey]bool{}
	var add func(k gpuKey)
	add = func(k gpuKey) {
		if have[k] {
			return
		}
		for axis, lines := range [2][]int32{m.t.X, m.t.Y} {
			from, size, flip := k.span(axis)
			if size <= gpuCell*16 {
				continue
			}
			for _, l := range lines {
				if l > from && l < from+size {
					a, b := k, k
					a[axis+2], b[axis], b[axis+2] = l-from, l, from+size-l
					if flip {
						a[axis+2], b[axis+2] = -a[axis+2], -b[axis+2]
					}
					add(a)
					add(b)
					return
				}
			}
		}
		have[k] = true
		m.rects = append(m.rects, k)
		p := k.part(img)
		m.t.Small = m.t.Small && p.Bounds().Dx() <= gpuSmall && p.Bounds().Dy() <= gpuSmall
		m.parts = append(m.parts, p)
	}
	for _, k := range order {
		add(k)
	}
	for v := range variants {
		if m.tints == nil {
			m.tints = map[string][]*image.NRGBA{}
		}
		for _, p := range m.parts {
			m.tints[v] = append(m.tints[v], gpuTinting(p, v))
		}
	}
	if !strips || frames && m.t.H > 512 {
		return m
	}
	// The strips: across the columns the parts have, for a cut at the top or bottom; and down
	// their rows, for one at a side, of the pictures that are not large.
	seen := [2]map[[2]int32]bool{{}, {}}
	for _, k := range order {
		for axis := range 2 {
			at, n := k[axis], k[axis+2]
			along, small := [2]int{m.t.H, m.t.W}[axis], max(m.t.W, m.t.H) <= gpuSmall
			if n <= 0 || n > gpuCell*16 || at%16 != 0 || n%16 != 0 || seen[axis][[2]int32{at, n}] || len(seen[axis]) >= 6 ||
				axis == 1 && !small && (along > gpuCell || !rects[k]) {
				continue
			}
			seen[axis][[2]int32{at, n}] = true
			s := gpuStrip{at: [2]int32{at, n}, rows: axis == 0}
			for i := range along {
				r := image.Rect(int(at/16), i, int((at+n)/16), i+1)
				if axis == 1 {
					r = image.Rect(i, int(at/16), i+1, int((at+n)/16))
				}
				p := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
				for y := range r.Dy() {
					o := img.PixOffset(r.Min.X, r.Min.Y+y)
					copy(p.Pix[y*p.Stride:], img.Pix[o:o+4*r.Dx()])
				}
				s.parts = append(s.parts, p)
			}
			m.strips = append(m.strips, s)
		}
	}
	return m
}

// gpuTinting is a part as a variant (gpuVariant) has it.
func gpuTinting(p *image.NRGBA, variant string) *image.NRGBA {
	out := image.NewNRGBA(p.Rect)
	copy(out.Pix, p.Pix)
	rgb, gray := uint32(0xFFFFFF), false
	for _, step := range strings.Split(variant, "#")[1:] {
		if step == "g" {
			gray = true
		} else if v, err := strconv.ParseUint(step[1:], 16, 32); err == nil {
			rgb = uint32(v)
		}
	}
	for i := 0; i+3 < len(out.Pix); i += 4 {
		c := uint32(out.Pix[i])<<16 | uint32(out.Pix[i+1])<<8 | uint32(out.Pix[i+2])
		if gray {
			c = grayed(c)
		}
		c = tintColor(c, rgb)
		out.Pix[i], out.Pix[i+1], out.Pix[i+2] = uint8(c>>16), uint8(c>>8), uint8(c)
	}
	return out
}

// gpuProvider is a bitmap provider of glyphs the shader draws.
func gpuProvider(file string, mode int, rows []string) map[string]any {
	return map[string]any{"type": "bitmap", "file": file, "height": 0, "ascent": gpuAscent(mode), "chars": rows}
}

// gpuPages are the Unicode pages every pack has the letters of (those the game's fonts have):
// Latin, Greek and Cyrillic, punctuation, arrows, signs, boxes and symbols.
var gpuPages = []rune{0x00, 0x01, 0x02, 0x03, 0x04, 0x20, 0x21, 0x22, 0x25, 0x26, 0x27}

// gpuMenus makes the glyphs and fonts of shader-placed menus. named are the pictures the screens'
// controls name, bound the folders bindings pick from.
func (b *builder) gpuMenus(at *DrawAtlas, named map[string]map[[2]int]bool, bound map[string]map[[2]int]bool) {
	lib := b.lib()
	dirs := screenPictureDirs(lib)
	dirs["textures/items"], dirs["textures/blocks"] = true, true
	need := lib.gpuNeed
	lib.gpuNeed = nil // what is laid out from here on is too late for this pack
	if need == nil || need.rects == nil {
		return // no screen was painted: no layout helper here
	}
	g := &gpuAtlas{Tex: map[string]*gpuTex{}, Solid: map[uint32]rune{}, Icons: map[rune]gpuPage{}, Plain: map[rune]rune{},
		More: map[rune]rune{}, Page: map[rune]rune{}}
	sheets := &gpuSheets{ab: atlasBuilder{next: gpuRunes, glyphs: map[[2]int][]*uiGlyph{}}, same: map[[32]byte]rune{}}
	main := []map[string]any{{"type": "space", "advances": gpuAdvances()}}
	third := slices.Clone(main)
	put := func(name string, img *image.NRGBA) string {
		var buf bytes.Buffer
		if pngFast.Encode(&buf, img) != nil {
			return ""
		}
		b.files["assets/"+Namespace+"/textures/"+name+".png"] = buf.Bytes()
		return Namespace + ":" + name + ".png"
	}
	dot := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		dot.SetNRGBA(0, y, color.NRGBA{255, 255, 255, 1})
	}
	main = append(main, map[string]any{"type": "bitmap", "file": put("ui/gdot", dot), "height": 8, "ascent": 7, "chars": []string{string(rune(gpuDot))}})

	// What forms asked for, by picture and variant.
	wanted, pages := map[string]map[string]bool{}, map[rune]bool{}
	for _, w := range b.in.PicWants {
		key, rest, _ := strings.Cut(w, "|")
		if key == "page" {
			if n, err := strconv.Atoi(rest); err == nil && n >= 0 && n < 256 {
				pages[rune(n)] = true
			}
			continue
		}
		base := baseOf(key)
		if wanted[base] == nil {
			wanted[base] = map[string]bool{}
		}
		if i := strings.LastIndex(key, "#t"); i >= 0 && len(key) == i+8 || strings.HasSuffix(key, "#g") {
			wanted[base][key] = true
		}
	}

	// The pictures.
	type job struct {
		key  string
		most int
	}
	var jobs [3][]job
	frames := lib.gpuFrames()
	room := make([]float64, len(gpuOtherMax))
	for _, key := range slices.Sorted(maps.Keys(lib.textures)) {
		t := lib.textures[key]
		if strings.Contains(key, "#") || strings.HasPrefix(key, "font/") {
			continue
		}
		_, isNamed := named[key]
		w, h, ok := (engineTextures{lib}).Size(key)
		if !ok || w <= 0 || h <= 0 {
			continue
		}
		folder := func() bool {
			if dirs[textureDir(key)] {
				return true
			}
			for d := range bound {
				if d != boundButtonDir && boundMatch(key, d) {
					return true
				}
			}
			return false
		}
		switch {
		case need.rects[key] != nil || wanted[key] != nil:
			jobs[0] = append(jobs[0], job{key, gpuSeenMax})
		case t.game:
			if strings.HasPrefix(key, "textures/ui/") {
				jobs[2] = append(jobs[2], job{key, gpuGameMax})
			}
		case isNamed:
			jobs[0] = append(jobs[0], job{key, gpuSeenMax})
		case folder():
			jobs[1] = append(jobs[1], job{key, 0})
			ps := frames.parts(w, h)
			for i, most := range gpuOtherMax {
				k := math.Min(1, float64(most)/float64(max(w, h)))
				area := float64(w) * float64(h) * k * k
				if len(ps) > 0 && max(w, h) > gpuCell {
					area = 0
					for p := range ps {
						area += float64(p[2]) * float64(p[3]) / 256
					}
				}
				room[i] += area
			}
		}
	}
	other := gpuOtherMax[len(gpuOtherMax)-1]
	for i, most := range gpuOtherMax {
		if room[i] <= gpuRoom {
			other = most
			break
		}
	}
	for i := range jobs[1] {
		jobs[1][i].most = other
	}
	all := append(append(jobs[0], jobs[1]...), jobs[2]...)
	exact := map[uint32]bool{}
	for c := range need.colours {
		exact[c] = true
	}
	strips := 0
	ordered(b, len(all), func(i int) *gpuMade {
		j := all[i]
		t := lib.textures[j.key]
		img := t.decodeUpTo(8192)
		if img == nil || img.Bounds().Empty() {
			return nil
		}
		variants := maps.Clone(need.tints[j.key])
		for v := range wanted[j.key] {
			if variants == nil {
				variants = map[string]bool{}
			}
			variants[v] = true
		}
		rects := need.rects[j.key]
		if max(img.Bounds().Dx(), img.Bounds().Dy()) > gpuCell {
			for k := range frames.parts(img.Bounds().Dx(), img.Bounds().Dy()) {
				if rects == nil {
					rects = map[gpuKey]bool{}
				}
				rects[k] = true
			}
		}
		return gpuPrepare(t, img, rects, variants, j.most, !t.game || need.rects[j.key] != nil)
	}, func(i int, m *gpuMade) {
		if m == nil {
			return
		}
		key := all[i].key
		g.Tex[key] = m.t
		if m.t.One {
			exact[m.t.Colour] = true
			for v := range need.tints[key] {
				c := gpuTinting(&image.NRGBA{Pix: []uint8{uint8(m.t.Colour >> 16), uint8(m.t.Colour >> 8), uint8(m.t.Colour), 255}, Stride: 4, Rect: image.Rect(0, 0, 1, 1)}, v)
				exact[uint32(c.Pix[0])<<16|uint32(c.Pix[1])<<8|uint32(c.Pix[2])] = true
			}
			return
		}
		for j, k := range m.rects {
			m.t.Rects[k] = sheets.add(m.parts[j])
		}
		for _, v := range slices.Sorted(maps.Keys(m.tints)) {
			t := *m.t
			t.Rects = map[gpuKey]rune{}
			for j, k := range m.rects {
				t.Rects[k] = sheets.add(m.tints[v][j])
			}
			g.Tex[v] = &t
		}
		for _, s := range m.strips {
			if strips >= gpuStripMax {
				break
			}
			n := sheets.count
			rs := make([]rune, len(s.parts))
			for j, p := range s.parts {
				rs[j] = sheets.add(p)
			}
			strips += sheets.count - n
			to := &m.t.Cols
			if s.rows {
				to = &m.t.Rows
			}
			if *to == nil {
				*to = map[[2]int32][]rune{}
			}
			(*to)[s.at] = rs
		}
	})

	// The colours: 16 steps a channel, then the exact ones seen.
	var colours []uint32
	for i := range uint32(4096) {
		colours = append(colours, (i>>8&15)*17<<16|(i>>4&15)*17<<8|(i&15)*17)
	}
	more := slices.Sorted(maps.Keys(exact))
	colours = append(colours, more[:min(len(more), 4096)]...)
	solid := image.NewNRGBA(image.Rect(0, 0, 64, (len(colours)+63)/64))
	var rows []string
	for i, c := range colours {
		solid.SetNRGBA(i%64, i/64, color.NRGBA{uint8(c >> 16), uint8(c >> 8), uint8(c), 255})
		r := sheets.ab.rune()
		if i < 4096 {
			g.Grid = append(g.Grid, r)
		} else {
			g.Solid[c] = r
		}
		if i%64 == 0 {
			rows = append(rows, "")
		}
		rows[i/64] += string(r)
	}
	for n := len(colours); n%64 != 0; n++ {
		rows[len(rows)-1] += "\x00"
	}
	main = append(main, gpuProvider(put("ui/gsolid", solid), gpuPicture, rows))

	// The letters. chars gives a sheet's rows their glyphs.
	chars := func(rows []string, to map[rune]rune) []string {
		var out []string
		for _, row := range rows {
			line := ""
			for _, r := range row {
				if r <= ' ' || r == 0xa0 || to[r] != 0 {
					line += "\x00"
					continue
				}
				to[r] = sheets.ab.rune()
				line += string(to[r])
			}
			out = append(out, line)
		}
		return out
	}
	var fourth, obf []map[string]any
	f := faceOf(withFace(0, lib.letters))
	g.Tall = f != nil && f.tall
	tall := f
	if f != nil && !f.tall {
		rows := chars(f.rows, g.Plain)
		file := Namespace + ":font/letters.png"
		main, fourth = append(main, gpuProvider(file, gpuLetter, rows)), append(fourth, gpuProvider(file, gpuItalic, rows))
		obf = append(obf, gpuProvider(file, gpuLetter, rows))
		tall = f.more
	} else {
		rows := chars(uiFontRows[0], g.Plain)
		file := "minecraft:font/ascii.png"
		main, fourth = append(main, gpuProvider(file, gpuLetter, rows)), append(fourth, gpuProvider(file, gpuItalic, rows))
		obf = append(obf, gpuProvider(file, gpuLetter, rows))
	}
	if tall != nil {
		if img, err := png.Decode(bytes.NewReader(tall.png)); err == nil {
			if sq := gpuSquare(toNRGBA(img), tall.rows); sq != nil {
				b.files["assets/"+Namespace+"/textures/font/gletters.png"] = sq
				rows := chars(tall.rows, g.More)
				file := Namespace + ":font/gletters.png"
				main, fourth = append(main, gpuProvider(file, gpuLetter, rows)), append(fourth, gpuProvider(file, gpuItalic, rows))
			}
		}
	}
	for i, px := range gpuTenCells {
		cell := px / tenDetail
		if px > tenCell*tenDetail {
			cell = px / 2
		}
		if f := faceOf(withFace(0, lib.paintTenAt(cell))); f != nil && f.ten {
			g.Ten[i] = map[rune]rune{}
			name := "font/gtitle" + strconv.Itoa(px)
			b.files["assets/"+Namespace+"/textures/"+name+".png"] = f.pngs[0]
			main = append(main, gpuProvider(Namespace+":"+name+".png", gpuLetter, chars(f.rows, g.Ten[i])))
		}
	}
	for _, p := range gpuPages {
		pages[p] = true
	}
	for p := range need.pages {
		pages[p] = true
	}
	for _, p := range slices.Sorted(maps.Keys(pages)) {
		if p >= glyphFirstPage && p <= glyphLastPage {
			continue
		}
		data, ok := lib.fontFile(gpuPageFile(p))
		if !ok {
			continue
		}
		ink := inkColumns(data)
		if ink == nil {
			continue
		}
		var rows []string
		for i, x := range ink {
			if i%16 == 0 {
				rows = append(rows, "")
			}
			if x < 0 {
				rows[i/16] += "\x00"
				continue
			}
			r := sheets.ab.rune()
			g.Page[p<<8|rune(i)] = r
			rows[i/16] += string(r)
		}
		name := "font/gpage" + strconv.FormatInt(int64(p), 16)
		b.files["assets/"+Namespace+"/textures/"+name+".png"] = data
		main = append(main, gpuProvider(Namespace+":"+name+".png", gpuLetter, rows))
	}
	for p := rune(glyphFirstPage); p <= glyphLastPage; p++ {
		t := lib.textures[gpuPageKey(p)]
		if t == nil || t.game && !need.pages[p] {
			continue
		}
		img := t.decodeUpTo(4096)
		if img == nil || img.Bounds().Dx() < 16 || img.Bounds().Dx()%16 != 0 || img.Bounds().Dy()%16 != 0 || img.Bounds().Dy() < 16 {
			continue
		}
		ic := gpuPage{R: make([]rune, 256), FW: img.Bounds().Dx() / 16, FH: img.Bounds().Dy() / 16}
		if ic.W, ic.H = ic.FW, ic.FH; max(ic.W, ic.H) > gpuIconCell {
			k := float64(gpuIconCell) / float64(max(ic.W, ic.H))
			ic.W, ic.H = max(1, round(float64(ic.W)*k)), max(1, round(float64(ic.H)*k))
			img = shrink(img, 16*ic.W, 16*ic.H)
		}
		var rows []string
		any := false
		for i := range 256 {
			if i%16 == 0 {
				rows = append(rows, "")
			}
			if !cellOpaque(img, i%16*ic.W, i/16*ic.H, ic.W, ic.H) {
				rows[i/16] += "\x00"
				continue
			}
			ic.R[i], any = sheets.ab.rune(), true
			rows[i/16] += string(ic.R[i])
		}
		if !any {
			continue
		}
		file := put("font/gicon"+strconv.FormatInt(int64(p), 16), img)
		main = append(main, gpuProvider(file, gpuPicture, rows))
		if ic.Small = ic.W <= 32 && ic.H <= 32; ic.Small {
			third = append(third, gpuProvider(file, gpuTinted, rows))
		}
		g.Icons[p] = ic
	}

	// The small ones are there twice: for tints the conversion did not see.
	small, large := &atlasBuilder{glyphs: map[[2]int][]*uiGlyph{}}, &atlasBuilder{glyphs: map[[2]int][]*uiGlyph{}}
	for sz, gl := range sheets.ab.glyphs {
		if sz[0] <= gpuSmall && sz[1] <= gpuSmall {
			small.glyphs[sz] = gl
		} else {
			large.glyphs[sz] = gl
		}
	}
	stats := &DrawAtlas{}
	for _, s := range b.writeSheets(small, stats, "ui/gs") {
		main, third = append(main, gpuProvider(s.file, gpuPicture, s.chars)), append(third, gpuProvider(s.file, gpuTinted, s.chars))
	}
	for _, s := range b.writeSheets(large, stats, "ui/gl") {
		main = append(main, gpuProvider(s.file, gpuPicture, s.chars))
	}
	g.Glyphs, g.Sheets, g.Bytes = sheets.count, stats.Sheets, stats.Bytes

	write := func(font string, ps []map[string]any) {
		data, _ := json.Marshal(map[string]any{"providers": ps})
		b.files["assets/"+strings.Replace(font, ":", "/font/", 1)+".json"] = data
	}
	write(gpuFont, main)
	write(gpuFont3, third)
	write(gpuFont4, append([]map[string]any{main[0]}, fourth...))
	write(gpuFontObf, obf)
	// The form icons and the client's own textures: icons.go's fonts, drawn by the shader.
	for name, data := range maps.Clone(b.files) {
		rest, ok := strings.CutPrefix(name, "assets/"+Namespace+"/font/")
		if !ok || rest != "icons.json" && (!strings.HasPrefix(rest, "game") || strings.Contains(rest, "v")) {
			continue
		}
		var font struct {
			Providers []struct {
				File  string   `json:"file"`
				Chars []string `json:"chars"`
			} `json:"providers"`
		}
		if json.Unmarshal(data, &font) != nil {
			continue
		}
		var ps []map[string]any
		for _, p := range font.Providers {
			ps = append(ps, gpuProvider(p.File, gpuPicture, p.Chars))
		}
		write(gpuIconFont(Namespace+":"+strings.TrimSuffix(rest, ".json")), ps)
	}
	at.gpu = g
}

// gpuIconCell is the largest side of an icon of the glyph sheets, as made.
const gpuIconCell = 48
