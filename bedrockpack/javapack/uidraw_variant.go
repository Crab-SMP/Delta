package javapack

import (
	"bytes"
	"fmt"
	"github.com/ezchr/delta/bedrockpack/jsonui"
	"image"
	"image/draw"
	"math"
	"strconv"
	"strings"
)

// Picture variants: what a sprite does to its texture that is fixed for the control (its uv
// region, a fill crop, a clip, its own nine-slice, grayscale, its alpha) is baked into a picture
// of its own, keyed by the texture and the steps after '#':
//
//	#c<x0>,<y0>,<x1>,<y1>  the texture pixels kept (uv / uv_size, fill: true, clip_ratio, clips_children)
//	#m<1|2|3>              mirrored across, down or both (a negative uv_size)
//	#n<l>,<t>,<r>,<b>      the control's nineslice_size in place of the texture's
//	#b<w>,<h>              a base_size in place of the texture's (0,0: none)
//	#g                     grayscale
//	#a<percent>            alpha times percent / 100
//	#s<percent>            a nine-slice at percent / 100 of its size: its borders shrink and grow with the screen
//
// The layout names a variant; the conversion makes the variants the screens were seen to draw
// (and the ones forms asked for, PicWants) like any other picture.

// variantKey adds a step to a texture key.
func variantKey(key, step string) string { return key + "#" + step }

// baseOf is a variant key's texture.
func baseOf(key string) string {
	if i := strings.IndexByte(key, '#'); i >= 0 {
		return key[:i]
	}
	return key
}

// makeVariant makes the picture of a variant key from its texture; nil when the texture is not
// there or a step cannot be read.
func (lib *uiLib) makeVariant(key string) *uiTexture {
	base := lib.textures[baseOf(key)]
	if base == nil || key == baseOf(key) {
		return nil
	}
	// A part of a picture too big to draw whole: the frames of an animation in one long strip.
	img := base.decodeUpTo(8192)
	if img == nil {
		return nil
	}
	out := &uiTexture{tga: false, nine: base.nine, isNine: base.isNine, game: base.game, base: base.base, rank: base.rank, pack: base.pack}
	// base_size says how the slice's borders are measured in the part shown, so it is applied
	// once that is cut, before any scale. One of the picture's own size changes nothing, and
	// must not stretch a part a scrolling panel left of the picture back to that size.
	if !hasBase(out.base, img.Bounds().Dx(), img.Bounds().Dy()) {
		out.base = [2]float64{}
	}
	applyOwnBase := func() {
		if out.isNine {
			img = applyBase(img, out.nine, out.base)
		}
		out.base = [2]float64{}
	}
	for _, step := range strings.Split(key[len(baseOf(key))+1:], "#") {
		if step == "" {
			return nil
		}
		nums := func() []int {
			var v []int
			for _, f := range strings.Split(step[1:], ",") {
				n, err := strconv.Atoi(f)
				if err != nil {
					return nil
				}
				v = append(v, n)
			}
			return v
		}
		switch step[0] {
		case 'c':
			v := nums()
			b := img.Bounds()
			if len(v) != 4 || v[0] < 0 || v[1] < 0 || v[2] > b.Dx() || v[3] > b.Dy() || v[2] <= v[0] || v[3] <= v[1] {
				return nil
			}
			c := image.NewNRGBA(image.Rect(0, 0, v[2]-v[0], v[3]-v[1]))
			for y := v[1]; y < v[3]; y++ {
				copy(c.Pix[(y-v[1])*c.Stride:], img.Pix[y*img.Stride+v[0]*4:y*img.Stride+v[2]*4])
			}
			img = c
		case 'm':
			v := nums()
			if len(v) != 1 || v[0] < 1 || v[0] > 3 {
				return nil
			}
			img = mirror(img, v[0]&1 != 0, v[0]&2 != 0)
		case 'b':
			w, h, ok := strings.Cut(step[1:], ",")
			bw, e1 := strconv.ParseFloat(w, 64)
			bh, e2 := strconv.ParseFloat(h, 64)
			if !ok || e1 != nil || e2 != nil {
				return nil
			}
			out.base = [2]float64{bw, bh}
		case 'n':
			v := nums()
			if len(v) != 4 {
				return nil
			}
			out.nine, out.isNine = [4]int{v[0], v[1], v[2], v[3]}, v[0]+v[1]+v[2]+v[3] > 0
		case 'g':
			// Rec. 601 luma, as a shader's grayscale.
			for i := 0; i+3 < len(img.Pix); i += 4 {
				l := uint8(math.Round(0.299*float64(img.Pix[i]) + 0.587*float64(img.Pix[i+1]) + 0.114*float64(img.Pix[i+2])))
				img.Pix[i], img.Pix[i+1], img.Pix[i+2] = l, l, l
			}
		case 'a':
			v := nums()
			if len(v) != 1 || v[0] < 0 || v[0] > 100 {
				return nil
			}
			for i := 3; i < len(img.Pix); i += 4 {
				img.Pix[i] = uint8(math.Round(float64(img.Pix[i]) * float64(v[0]) / 100))
			}
		case 's':
			v := nums()
			if len(v) != 1 || v[0] < 10 || v[0] > 400 {
				return nil
			}
			applyOwnBase()
			img, out.nine = scaleNine(img, out.nine, float64(v[0])/100)
		default:
			return nil
		}
	}
	applyOwnBase()
	var buf bytes.Buffer
	if encodePNG(&buf, img) != nil {
		return nil
	}
	out.data = buf.Bytes()
	return out
}

// mirror is img turned over across, down or both.
func mirror(img *image.NRGBA, across, down bool) *image.NRGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			sx, sy := x, y
			if across {
				sx = w - 1 - x
			}
			if down {
				sy = h - 1 - y
			}
			out.SetNRGBA(x, y, img.NRGBAAt(sx, sy))
		}
	}
	return out
}

// hasBase reports whether the slice's borders are measured against a base_size that is not the
// picture's own size.
func hasBase(base [2]float64, w, h int) bool {
	return base[0] > 0 && base[1] > 0 && (base[0] != float64(w) || base[1] != float64(h))
}

// applyBase makes a nine-slice with a base_size one without: Bedrock takes margin * size /
// base_size texels of the picture for a border and draws it margin units wide
// (SpriteComponent's nine-slice), so the picture is remade at base_size, the borders and the
// middle each sampled from their own part.
func applyBase(img *image.NRGBA, nine [4]int, base [2]float64) *image.NRGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if !hasBase(base, w, h) {
		return img
	}
	// The source texel of every pixel across, or down.
	axis := func(size, a, b int, bs float64) []int {
		mid := max(1, round(bs)-a-b)
		sa, sb := float64(a)*float64(size)/bs, float64(b)*float64(size)/bs
		out := make([]int, a+mid+b)
		for i := range out {
			var s float64
			switch at := float64(i) + 0.5; {
			case i < a:
				s = at * sa / float64(a)
			case i >= a+mid:
				s = float64(size) - sb + (at-float64(a+mid))*sb/float64(b)
			default:
				s = sa + (at-float64(a))*(float64(size)-sa-sb)/float64(mid)
			}
			out[i] = max(0, min(size-1, int(math.Floor(s))))
		}
		return out
	}
	xs, ys := axis(w, nine[0], nine[2], base[0]), axis(h, nine[1], nine[3], base[1])
	out := image.NewNRGBA(image.Rect(0, 0, len(xs), len(ys)))
	for y, sy := range ys {
		for x, sx := range xs {
			out.SetNRGBA(x, y, img.NRGBAAt(sx, sy))
		}
	}
	return out
}

// scaleNine scales a nine-slice picture: its borders and its middle each on their own, so a border
// of one pixel stays one and does not run into the middle.
func scaleNine(img *image.NRGBA, nine [4]int, f float64) (*image.NRGBA, [4]int) {
	sw, sh := img.Bounds().Dx(), img.Bounds().Dy()
	cut := func(size, a, b int) ([4]int, [4]int) { // the parts' edges in the source and scaled
		if a+b >= size { // as atlasBuilder.nine: the last pixel before the far border is the middle
			a = min(a, (size-1)/2)
			b = min(b, size-1-a)
		}
		s := [4]int{0, a, size - b, size}
		var d [4]int
		for i := range 3 {
			d[i+1] = d[i]
			if n := s[i+1] - s[i]; n > 0 {
				d[i+1] += scaledDim(n, f)
			}
		}
		return s, d
	}
	xs, xd := cut(sw, nine[0], nine[2])
	ys, yd := cut(sh, nine[1], nine[3])
	out := image.NewNRGBA(image.Rect(0, 0, xd[3], yd[3]))
	for j := range 3 {
		for i := range 3 {
			w, h := xs[i+1]-xs[i], ys[j+1]-ys[j]
			if w <= 0 || h <= 0 {
				continue
			}
			part := image.NewNRGBA(image.Rect(0, 0, w, h))
			draw.Draw(part, part.Bounds(), img, img.Bounds().Min.Add(image.Pt(xs[i], ys[j])), draw.Src)
			to := image.Rect(xd[i], yd[j], xd[i+1], yd[j+1])
			draw.Draw(out, to, resize(part, to.Dx(), to.Dy()), image.Point{}, draw.Src)
		}
	}
	return out, [4]int{xd[1], yd[1], xd[3] - xd[2], yd[3] - yd[2]}
}

// cutPicture is the part of the picture im, at x, y, w, h, from cy on ch high: a scrolling panel
// shows no more of it. Its glyphs are made once a form asked for them (PicWants); until then
// the picture is drawn whole when most of it shows.
func (lib *uiLib) cutPicture(im DrawImage, x, y, w, h, cy, ch float64) (DrawImage, bool) {
	tw, th, ok := (engineTextures{lib}).Size(im.Tex)
	if !ok || tw <= 0 || th <= 0 || h <= 0 {
		return im, false
	}
	part := picture(variantKey(im.Tex, cropStep(tw, th, 0, (cy-y)/h, 1, (cy+ch-y)/h)), x, cy, w, ch, im.Tint)
	part.cut = true
	if ch >= h*0.6 {
		part.whole = &im
	}
	return part, true
}

// cutFrame is the nine-slice im, already only as high as it shows, with its top and bottom
// borders cut by as many units as the panel cuts off the frame there: the client's frame goes on
// under the edge. Until a form asked for that variant (PicWants) the frame is drawn closed.
func (lib *uiLib) cutFrame(im DrawImage, top, bottom int) DrawImage {
	t := lib.textures[im.Tex]
	tw, th, ok := (engineTextures{lib}).Size(im.Tex)
	if t == nil || !ok || unscaled(im.Tex) != im.Tex || t.isNine && hasBase(t.base, tw, th) {
		return im // (with a base_size the borders are not texels: the frame stays closed)
	}
	nine, y0, y1 := t.nine, 0, th
	if k := min(top, nine[1]); k > 0 {
		y0, nine[1] = k, nine[1]-k
	}
	if k := min(bottom, nine[3]); k > 0 {
		y1, nine[3] = th-k, nine[3]-k
	}
	if nine == t.nine || y1 <= y0 {
		return im
	}
	part := im
	part.Tex = variantKey(variantKey(im.Tex, fmt.Sprintf("c0,%d,%d,%d", y0, tw, y1)), fmt.Sprintf("n%d,%d,%d,%d", nine[0], nine[1], nine[2], nine[3]))
	part.cut, part.whole = true, &im
	return part
}

// cropStep is the #c step keeping fractions fx0..fx1, fy0..fy1 of a w x h texture.
func cropStep(w, h int, fx0, fy0, fx1, fy1 float64) string {
	x0, y0 := int(math.Round(fx0*float64(w))), int(math.Round(fy0*float64(h)))
	x1, y1 := int(math.Round(fx1*float64(w))), int(math.Round(fy1*float64(h)))
	x1, y1 = max(x1, x0+1), max(y1, y0+1)
	return fmt.Sprintf("c%d,%d,%d,%d", x0, y0, min(x1, w), min(y1, h))
}

// addVariants makes the variant pictures named by these keys (seen or asked for).
func (lib *uiLib) addVariants(keys map[string]bool) {
	for k := range keys {
		if strings.IndexByte(k, '#') > 0 && lib.textures[k] == nil {
			if t := lib.makeVariant(k); t != nil {
				lib.textures[k] = t
			}
		}
	}
}

// numPair reads a [a, b] of numbers.
func numPair(v any) (float64, float64, bool) {
	l, ok := v.([]any)
	if !ok || len(l) != 2 {
		return 0, 0, false
	}
	a, ok1 := l[0].(float64)
	c, ok2 := l[1].(float64)
	return a, c, ok1 && ok2
}

// propOrBound is a sprite setting: the bound #name when a binding wrote it, else the control's.
func (b *uiBuild) propOrBound(n *uiInst, k string) any {
	if n.ctl != nil {
		if v, ok := n.ctl.Bag["#"+k]; ok && v != nil {
			return v
		}
	}
	v := b.val(n, k)
	if s, ok := v.(string); ok && strings.HasPrefix(s, "#") && n.ctl != nil {
		return n.ctl.Bag[s]
	}
	return v
}

// staticClip is the rect (drawn pixels) the control's clipping ancestors (clips_children) leave
// it, when none of them scrolls (a scrolling panel cuts by its own rules); nil when none clips.
func (b *uiBuild) staticClip(n *uiInst, sc float64) *[4]float64 {
	if c := n.ctl.Clip; c != nil { // the layout helper's
		x, y := n.x+(c[0]-n.ctl.Rect[0])*sc, n.y+(c[1]-n.ctl.Rect[1])*sc
		return &[4]float64{x, y, x + c[2]*sc, y + c[3]*sc}
	}
	var r *[4]float64
	for p := n.ctl.Parent; p != nil; p = p.Parent {
		if p.Type == "scroll_view" {
			return nil
		}
		if p.Visible && jsonui.Truthy(p.Props["clips_children"]) {
			c := [4]float64{p.Rect[0] * sc, p.Rect[1] * sc, (p.Rect[0] + p.Rect[2]) * sc, (p.Rect[1] + p.Rect[3]) * sc}
			if r == nil {
				r = &c
			} else {
				r[0], r[1], r[2], r[3] = math.Max(r[0], c[0]), math.Max(r[1], c[1]), math.Min(r[2], c[2]), math.Min(r[3], c[3])
			}
		}
	}
	return r
}

// spriteVariant applies what the sprite does to its texture and rect that a font glyph cannot do
// at draw time, as a picture variant: uv / uv_size (the texture part shown), fill: true
// (SpriteComponent::_drawFilled: the texture cut to the rect's shape, centred), clip_direction +
// clip_ratio (SpriteComponent::_getClippedInfo: left keeps the left part, right the right part,
// up the top, down the bottom, center the middle; the rect and the texture part shrink alike), a
// static clips_children cut, the control's own nineslice_size, grayscale and a partial alpha
// (effective alpha in 5% steps). ok is false when nothing is left to draw.
func (b *uiBuild) spriteVariant(n *uiInst, tex string, x, y, w, h float64) (string, float64, float64, float64, float64, bool) {
	t := b.lib.textures[tex]
	if t == nil {
		return tex, x, y, w, h, true
	}
	iw, ih, ok := (engineTextures{b.lib}).Size(tex)
	if !ok || iw <= 0 || ih <= 0 {
		return tex, x, y, w, h, true
	}
	tw, th := float64(iw), float64(ih)
	if q := n.ctl.Quad; q != nil && !t.isNine {
		// The layout helper says where the picture is drawn and which part of it: taken as it is.
		if len(q) < 10 || q[8] <= 0 || q[9] <= 0 {
			return tex, x, y, w, h, false
		}
		x, y, w, h = n.x+(q[0]-n.ctl.Rect[0])*b.scale, n.y+(q[1]-n.ctl.Rect[1])*b.scale, q[2]*b.scale, q[3]*b.scale
		fx, fy := tw/q[8], th/q[9]
		if w <= 0 || h <= 0 || q[6] == 0 || q[7] == 0 {
			return tex, x, y, w, h, false
		}
		u0, u1, across := span(q[4]*fx, q[6]*fx)
		v0, v1, down := span(q[5]*fy, q[7]*fy)
		return b.variantSteps(n, t, tex, iw, ih, u0, v0, u1, v1, flip(across, down), nil), x, y, w, h, true
	}
	isNine := t.isNine || b.controlNine(n) != nil
	u0, v0, u1, v1 := 0.0, 0.0, tw, th
	across, down := false, false
	a, c, hasUV := numPair(b.propOrBound(n, "uv"))
	if hasUV {
		u0, v0 = a, c
	}
	if sw, sh, ok := numPair(b.propOrBound(n, "uv_size")); ok && sw != 0 && sh != 0 {
		// A negative uv_size mirrors the part it spans.
		u0, u1, across = span(u0, sw)
		v0, v1, down = span(v0, sh)
	}
	u0, v0, u1, v1 = math.Max(0, u0), math.Max(0, v0), math.Min(tw, u1), math.Min(th, v1)
	if u1 <= u0 || v1 <= v0 {
		return tex, x, y, w, h, false
	}
	if f, _ := b.propOrBound(n, "fill").(bool); f && !isNine && w > 0 && h > 0 {
		ra, ta := w/h, (u1-u0)/(v1-v0)
		if ta > ra { // texture wider: cut its sides
			cw := (v1 - v0) * ra
			u0 += ((u1 - u0) - cw) / 2
			u1 = u0 + cw
		} else {
			ch := (u1 - u0) / ra
			v0 += ((v1 - v0) - ch) / 2
			v1 = v0 + ch
		}
	}
	// clip_direction + clip_ratio
	dir, _ := b.propOrBound(n, "clip_direction").(string)
	r := jsonui.Num(b.propOrBound(n, "clip_ratio"))
	var margins *[4]int // the slice's borders where the cut leaves not all of them
	if dir != "" && r > 0 && r < 1 && isNine && !hasBase(t.base, iw, ih) {
		m := t.nine
		if cn := b.controlNine(n); cn != nil {
			m = *cn
		}
		// The border on the side kept stays whole, the middle is cut by the ratio of the
		// middle, whole texels, and the far border is not drawn.
		cutAxis := func(p, size, q0, q1 float64, lo, hi int, keepEnd bool) (float64, float64, float64, float64, bool) {
			mid, shown := q1-q0-float64(lo+hi), size-float64(lo+hi)*b.scale
			if mid <= 0 || shown <= 0 {
				return p, size, q0, q1, false
			}
			keep := 1 - math.Floor(r*mid)/mid
			if keepEnd {
				end := float64(hi)*b.scale + shown*keep
				return p + size - end, end, q1 - float64(hi) - mid*keep, q1, true
			}
			return p, float64(lo)*b.scale + shown*keep, q0, q0 + float64(lo) + mid*keep, true
		}
		switch dir {
		case "left", "right":
			var ok bool
			if x, w, u0, u1, ok = cutAxis(x, w, u0, u1, m[0], m[2], dir == "right"); ok {
				if dir == "right" {
					m[0] = 0
				} else {
					m[2] = 0
				}
				margins, r = &m, 0
			}
		case "up", "down":
			var ok bool
			if y, h, v0, v1, ok = cutAxis(y, h, v0, v1, m[1], m[3], dir == "down"); ok {
				if dir == "down" {
					m[1] = 0
				} else {
					m[3] = 0
				}
				margins, r = &m, 0
			}
		}
	}
	if dir != "" && r > 0 {
		r = math.Min(r, 1)
		cut := func(p0, p1, q0, q1 float64, keepEnd, centre bool) (float64, float64, float64, float64) {
			dp, dq := (p1-p0)*r, (q1-q0)*r
			switch {
			case centre:
				return p0 + dp/2, p1 - dp/2, q0 + dq/2, q1 - dq/2
			case keepEnd:
				return p0 + dp, p1, q0 + dq, q1
			}
			return p0, p1 - dp, q0, q1 - dq
		}
		switch dir {
		case "left", "right":
			var x1 float64
			x, x1, u0, u1 = cut(x, x+w, u0, u1, dir == "right", false)
			w = x1 - x
		case "up", "down":
			var y1 float64
			y, y1, v0, v1 = cut(y, y+h, v0, v1, dir == "down", false)
			h = y1 - y
		case "center":
			var x1, y1 float64
			x, x1, u0, u1 = cut(x, x+w, u0, u1, false, true)
			y, y1, v0, v1 = cut(y, y+h, v0, v1, false, true)
			w, h = x1-x, y1-y
		}
		if w < 1 || h < 1 {
			return tex, x, y, w, h, false
		}
	}
	// a static clips_children cut (plain pictures: a nine-slice is cut by its own bands)
	if c := b.staticClip(n, b.scale); c != nil && w > 0 && h > 0 {
		cx0, cy0, cx1, cy1 := math.Max(x, c[0]), math.Max(y, c[1]), math.Min(x+w, c[2]), math.Min(y+h, c[3])
		if cx1-cx0 < math.Min(1, w)-0.01 || cy1-cy0 < math.Min(1, h)-0.01 {
			return tex, x, y, w, h, false
		}
		if !isNine && (cx0 > x || cy0 > y || cx1 < x+w || cy1 < y+h) {
			du, dv := (u1-u0)/w, (v1-v0)/h
			u0, u1 = u0+(cx0-x)*du, u0+(cx1-x)*du
			v0, v1 = v0+(cy0-y)*dv, v0+(cy1-y)*dv
			x, y, w, h = cx0, cy0, cx1-cx0, cy1-cy0
		}
	}
	return b.variantSteps(n, t, tex, iw, ih, u0, v0, u1, v1, flip(across, down), margins), x, y, w, h, true
}

// span is a part of a texture from at, size long: its ends in order, and whether it runs
// backwards.
func span(at, size float64) (float64, float64, bool) {
	if size < 0 {
		return at + size, at, true
	}
	return at, at + size, false
}

// flip is the #m step's number for a picture mirrored across and down (0: neither).
func flip(across, down bool) int {
	f := 0
	if across {
		f |= 1
	}
	if down {
		f |= 2
	}
	return f
}

// controlNine is the control's own nineslice_size, nil when it has none with a border: one of
// all zeros leaves the texture's slice as it is.
func (b *uiBuild) controlNine(n *uiInst) *[4]int {
	if v := nineOf(b.propOrBound(n, "nineslice_size")); v != nil && *v != [4]int{} {
		return v
	}
	return nil
}

// pictureAlpha is how opaque a picture is drawn: the control's effective alpha times the fourth
// part of its color.
func (b *uiBuild) pictureAlpha(n *uiInst) float64 {
	a := jsonui.EffAlpha(n.ctl)
	if c, ok := b.val(n, "color").([]any); ok && len(c) >= 4 {
		if f, ok := c[3].(float64); ok {
			a *= math.Max(0, math.Min(1, f))
		}
	}
	return a
}

// variantSteps is the picture variant for the part u0, v0 .. u1, v1 of tex as the control draws
// it, mirrored by m (flip), with margins in place of the slice's borders when given.
func (b *uiBuild) variantSteps(n *uiInst, t *uiTexture, tex string, iw, ih int, u0, v0, u1, v1 float64, m int, margins *[4]int) string {
	tw, th := float64(iw), float64(ih)
	var steps []string
	if u0 > 0 || v0 > 0 || u1 < tw || v1 < th {
		steps = append(steps, cropStep(iw, ih, u0/tw, v0/th, u1/tw, v1/th))
	}
	if m != 0 {
		steps = append(steps, "m"+strconv.Itoa(m))
	}
	nine := b.controlNine(n)
	if margins != nil {
		nine = margins
	}
	if nine != nil && (!t.isNine || *nine != t.nine) {
		steps = append(steps, fmt.Sprintf("n%d,%d,%d,%d", nine[0], nine[1], nine[2], nine[3]))
	}
	if bw, bh, ok := numPair(b.propOrBound(n, "base_size")); ok && (t.isNine || nine != nil) && hasBase([2]float64{bw, bh}, iw, ih) {
		steps = append(steps, fmt.Sprintf("b%g,%g", bw, bh))
	}
	if jsonui.Truthy(b.propOrBound(n, "grayscale")) {
		steps = append(steps, "g")
	}
	if a := b.pictureAlpha(n); a < 0.975 {
		steps = append(steps, fmt.Sprintf("a%d", int(math.Round(a*20))*5))
	}
	if len(steps) > 0 {
		tex = tex + "#" + strings.Join(steps, "#")
	}
	return b.lib.scaledNine(tex, b.scale)
}

// scaledNine is the picture of a nine-slice on a screen drawn at scale f; other pictures as they are.
func (lib *uiLib) scaledNine(tex string, f float64) string {
	p := int(math.Round(f * 100))
	if t := lib.textures[baseOf(tex)]; p <= 0 || p == 100 || t == nil || strings.Contains(tex, "#s") || !t.isNine && !strings.Contains(tex, "#n") {
		return tex
	}
	return variantKey(tex, "s"+strconv.Itoa(p))
}

// unscaled is a picture's key without the scale scaledNine gave it.
func unscaled(tex string) string {
	if i := strings.LastIndex(tex, "#s"); i > 0 {
		return tex[:i]
	}
	return tex
}

// nineOf reads a nineslice_size: a number, [x, y] or [left, top, right, bottom].
func nineOf(v any) *[4]int {
	switch t := v.(type) {
	case float64:
		n := int(t)
		return &[4]int{n, n, n, n}
	case []any:
		var f []int
		for _, e := range t {
			x, ok := e.(float64)
			if !ok {
				return nil
			}
			f = append(f, int(x))
		}
		switch len(f) {
		case 2:
			return &[4]int{f[0], f[1], f[0], f[1]}
		case 4:
			return &[4]int{f[0], f[1], f[2], f[3]}
		}
	}
	return nil
}
