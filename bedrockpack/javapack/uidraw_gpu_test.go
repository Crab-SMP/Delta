package javapack

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// gpuShown is a glyph as the text shader puts it: its picture in a box of the screen.
type gpuShown struct {
	mode       int
	r          rune
	img        *image.NRGBA
	cell       image.Rectangle
	x, y, w, h float64
	rgb        uint32
	alpha      uint8
}

// gpuFontSim is the pack's menu fonts as the client reads them.
type gpuFontSim struct {
	adv   map[string]map[rune]float64
	glyph map[string]map[rune]gpuShown // mode, img and cell
	files map[string][]byte
	imgs  map[string]*image.NRGBA
}

func newGPUFontSim(t *testing.T, files map[string][]byte) *gpuFontSim {
	t.Helper()
	fs := &gpuFontSim{adv: map[string]map[rune]float64{}, glyph: map[string]map[rune]gpuShown{}, files: files, imgs: map[string]*image.NRGBA{}}
	for name, data := range files {
		rest, ok := strings.CutPrefix(name, "assets/"+Namespace+"/font/g")
		if !ok || strings.HasPrefix(rest, "ame") {
			continue
		}
		font := Namespace + ":g" + strings.TrimSuffix(rest, ".json")
		var f struct {
			Providers []struct {
				Type, File     string
				Height, Ascent int
				Chars          []string
				Advances       map[string]float64
			}
		}
		if err := json.Unmarshal(data, &f); err != nil {
			t.Fatal(name, err)
		}
		fs.adv[font], fs.glyph[font] = map[rune]float64{}, map[rune]gpuShown{}
		for _, p := range f.Providers {
			for s, a := range p.Advances {
				fs.adv[font][[]rune(s)[0]] = a
			}
			if p.Type != "bitmap" {
				continue
			}
			if p.Ascent > p.Height {
				t.Errorf("%s: ascent %d over height %d", font, p.Ascent, p.Height)
			}
			if p.Height == 8 {
				fs.adv[font][[]rune(p.Chars[0])[0]] = 2
				continue
			}
			img := fs.load(p.File)
			cols := len([]rune(p.Chars[0]))
			for y, row := range p.Chars {
				if len([]rune(row)) != cols {
					t.Fatalf("%s %s: rows of %d and %d", font, p.File, cols, len([]rune(row)))
				}
				for x, r := range []rune(row) {
					if r == 0 {
						continue
					}
					if _, ok := fs.glyph[font][r]; ok {
						t.Fatalf("%s: %x twice", font, r)
					}
					g := gpuShown{mode: (7 - p.Ascent) / 8192, r: r, img: img}
					if img != nil {
						w, h := img.Bounds().Dx()/cols, img.Bounds().Dy()/len(p.Chars)
						g.cell = image.Rect(x*w, y*h, (x+1)*w, (y+1)*h)
						if w > gpuCell || h > gpuCell {
							t.Errorf("%s: a cell of %dx%d", p.File, w, h)
						}
					}
					fs.glyph[font][r], fs.adv[font][r] = g, 1
				}
			}
		}
	}
	return fs
}

func (fs *gpuFontSim) load(file string) *image.NRGBA {
	if img, ok := fs.imgs[file]; ok {
		return img
	}
	ns, p, _ := strings.Cut(file, ":")
	var img *image.NRGBA
	if src, err := png.Decode(bytes.NewReader(fs.files["assets/"+ns+"/textures/"+p])); err == nil {
		img = toNRGBA(src)
	}
	fs.imgs[file] = img
	return img
}

// decode reads a compiled screen's first line as the client and the shader do.
func (fs *gpuFontSim) decode(t *testing.T, c *Compiled) []gpuShown {
	t.Helper()
	if !c.GPU {
		t.Fatal("not placed by the shader")
	}
	var out []gpuShown
	pen, dots := 0.0, 0
	for _, run := range c.Lines[0] {
		for _, r := range run.Text {
			font := run.Font
			if strings.HasPrefix(font, Namespace+":ggame") || font == gpuClientsF { // the client's files are not here
				out = append(out, gpuShown{mode: -1, r: r})
				if font == gpuClientsF {
					t.Logf("the client's own %q", r)
					pen += float64(gpuClientAdvance(r))
				} else {
					pen++
				}
				continue
			}
			adv, ok := fs.adv[font][r]
			if !ok {
				t.Fatalf("%s has no %x", font, r)
			}
			if font == gpuFont && r == gpuDot {
				dots++
			}
			if pen > float64(c.Width+1) || math.Abs(pen) >= 1<<22 {
				t.Fatalf("the pen is at %v", pen)
			}
			if g, ok := fs.glyph[font][r]; ok {
				if run.Color != gpuMarker || run.Bold || run.Italic || run.Click >= 0 {
					t.Fatalf("a glyph's run is %+v", run)
				}
				yi := -math.Floor(pen / 2048)
				if yi < 9 || yi > 2047 || pen >= -16384 {
					t.Fatalf("pen %v", pen)
				}
				v := run.ShadowARGB()
				g.x, g.y, g.rgb, g.alpha = pen+2048*yi, (yi-gpuBase)/4, 0xFFFFFF, uint8(v>>24)
				switch g.mode {
				case gpuTinted:
					i := v >> 24
					ch := func(n uint32) uint32 { return n % 6 * 51 }
					g.rgb, g.alpha = ch(i/36)<<16|ch(i/6)<<8|ch(i), 255
					if i >= 216 {
						n := uint32(math.Round(float64(i-216) / 39 * 255))
						g.rgb = n<<16 | n<<8 | n
					}
					fallthrough
				case gpuPicture:
					g.w, g.h = float64(v>>12&4095)/4, float64(v&4095)/4
				default:
					a := float64(v >> 24)
					if g.w = a / 8; a >= 192 {
						g.w = a/2 - 72
					}
					g.h, g.rgb, g.alpha = g.w, v&0xFFFFFF, 255
				}
				out = append(out, g)
			}
			pen += adv
		}
	}
	if dots != 1 {
		t.Errorf("%d normal glyphs hold the line", dots)
	}
	if pen != float64(c.Width+1) {
		t.Errorf("the line ends at %v of %d", pen, c.Width+1)
	}
	for _, l := range c.Lines[1:] {
		pen := 0.0
		for _, run := range l {
			for _, r := range run.Text {
				pen += fs.adv[gpuFont][r]
			}
		}
		if pen != float64(c.Width+1) {
			t.Errorf("a line of click areas ends at %v", pen)
		}
	}
	return out
}

// gpuDraw draws glyphs z screen pixels a GUI pixel large, a texel under each pixel's middle.
func gpuDraw(img *image.NRGBA, gs []gpuShown, z float64) {
	for _, g := range gs {
		if g.img == nil || g.w <= 0 || g.h <= 0 {
			continue
		}
		slant := 0.0
		if g.mode == gpuItalic {
			slant = g.w / 8
		}
		for y := int(math.Ceil(g.y*z - 0.5)); float64(y)+0.5 < (g.y+g.h)*z; y++ {
			v := ((float64(y)+0.5)/z - g.y) / g.h
			for x := int(math.Ceil((g.x+slant*(1-v))*z - 0.5)); float64(x)+0.5 < (g.x+slant*(1-v)+g.w)*z; x++ {
				u := ((float64(x)+0.5)/z - g.x - slant*(1-v)) / g.w
				p := g.img.NRGBAAt(g.cell.Min.X+min(g.cell.Dx()-1, max(0, int(u*float64(g.cell.Dx())))), g.cell.Min.Y+min(g.cell.Dy()-1, max(0, int(v*float64(g.cell.Dy())))))
				if g.mode == gpuPicture || g.mode == gpuTinted || p.A > 0 {
					gpuBlend(img, x, y, p, g.rgb, g.alpha)
				}
			}
		}
	}
}

func gpuBlend(img *image.NRGBA, x, y int, p color.NRGBA, rgb uint32, alpha uint8) {
	a := uint32(p.A) * uint32(alpha) / 255
	if a < 26 || !(image.Point{x, y}).In(img.Rect) { // the fragment shader's discard
		return
	}
	c, d := tintColor(uint32(p.R)<<16|uint32(p.G)<<8|uint32(p.B), rgb), img.NRGBAAt(x, y)
	mix := func(s uint32, o uint8) uint8 { return uint8(((s&255)*a + uint32(o)*(255-a)) / 255) }
	img.SetNRGBA(x, y, color.NRGBA{mix(c>>16, d.R), mix(c>>8, d.G), mix(c, d.B), 255})
}

// gpuTestAtlas makes the menus' glyphs of a lib whose passes saw what gpuNeed has.
func gpuTestAtlas(t *testing.T, lib *uiLib, wants ...string) (*DrawAtlas, *gpuFontSim) {
	t.Helper()
	b := &builder{in: &Input{PicWants: wants}, files: map[string][]byte{}, res: &Result{}, uiLib: lib}
	at := &DrawAtlas{lib: lib}
	b.writeFaces()
	b.gpuMenus(at, map[string]map[[2]int]bool{}, nil)
	if !at.GPU() {
		t.Fatal("no glyphs")
	}
	return at, newGPUFontSim(t, b.files)
}

// gpuScreen lays a made frame out for the shader; the atlas knows the frame seen (its own "").
func gpuScreen(t *testing.T, seen, frame string) (*Compiled, []gpuShown, *DrawAtlas) {
	t.Helper()
	t.Setenv("DELTA_JSONUI_PAINT", "")
	if seen == "" {
		seen = frame
	}
	lib := paintPack()
	lib.gpuNeed = &gpuNeed{}
	fakeHelper(t, seen, "state", "paint")
	if dl, ok := lib.layoutAt(&DrawData{Title: "t"}, 1); !ok {
		t.Fatalf("not drawn: %v", dl.Missing)
	}
	at, fs := gpuTestAtlas(t, lib)
	lib.gpuNeed = nil
	fakeHelper(t, frame, "state", "paint")
	dl := lib.layoutGPU(&DrawData{Title: "t", GPU: true})
	if dl == nil {
		t.Fatal("not laid out")
	}
	dl.gpu.scale = 1
	dl.W, dl.H = 440, 260
	dl.X0, dl.Y0 = 100, 100
	c := at.Compile(dl)
	return c, fs.decode(t, c), at
}

// Moves give their distance, and never pass the place they go to on the right.
func TestGPUMove(t *testing.T) {
	adv := gpuAdvances()
	for _, q := range []int{0, 1, -1, 3, 8, 9, 15, 16, 17, -8, -9, 24, 255, 256, 4095, 122560, -122560, 16777215, -16777215, 9999999, 7 << 20, -(7 << 20)} {
		at, most := 0.0, 0.0
		for _, r := range gpuMove(q) {
			a, ok := adv[string(r)]
			if !ok {
				t.Fatalf("%d: no glyph %x", q, r)
			}
			at += a
			most = max(most, at)
		}
		if at != float64(q)/4 || q > 0 && most > at || q < 0 && most > 0 {
			t.Errorf("%d quarters: %v, passing %v", q, at, most)
		}
	}
	for px := 1.0; px <= 55; px += 0.7 {
		a := float64(gpuSide(px))
		side := a / 8
		if a >= 192 {
			side = a/2 - 72
		}
		if math.Abs(side-px) > 0.25 {
			t.Errorf("a cell of %v is %v", px, side)
		}
	}
}

// compareGPU draws a frame's quads from the paint list and from the glyphs.
func compareGPU(t *testing.T, lib *uiLib, frame string, gs []gpuShown) {
	t.Helper()
	var fr perlinFrame
	if err := json.Unmarshal([]byte(frame), &fr); err != nil {
		t.Fatal(err)
	}
	const z = 4
	want, got := image.NewNRGBA(image.Rect(0, 0, 440*z, 260*z)), image.NewNRGBA(image.Rect(0, 0, 440*z, 260*z))
	for i := range fr.Paint.Ops {
		op := &fr.Paint.Ops[i]
		if op.O == paintQuad {
			gpuExpect(want, lib, fr.Paint, op, 100, 100, 1, z)
		}
	}
	gpuDraw(got, gs, z)
	bad := 0
	for y := range 260 * z {
		for x := range 440 * z {
			if a, b := want.NRGBAAt(x, y), got.NRGBAAt(x, y); a != b {
				if bad++; bad < 4 {
					t.Errorf("%v,%v: %v, want %v", float64(x)/z+100, float64(y)/z+100, b, a)
				}
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d pixels differ", bad)
	}
}

// gpuExpect draws a quad op as the renderer does, from the texture itself.
func gpuExpect(img *image.NRGBA, lib *uiLib, p *paintList, op *paintOp, x0, y0, sc, z float64) bool {
	info := p.Tex[op.T]
	tex := lib.gpuSheet("test "+info.Ref, func() []byte {
		var b bytes.Buffer
		if t := lib.textures[paintKey(info.Ref)]; t != nil {
			if im := t.decodeUpTo(8192); im != nil {
				encodePNG(&b, im)
			}
		}
		return b.Bytes()
	})
	vis, ok := cutRect(op.D, op.Clip)
	if tex == nil || !ok {
		return tex != nil
	}
	fx, fy := float64(tex.Bounds().Dx())/float64(info.W), float64(tex.Bounds().Dy())/float64(info.H)
	rgb, alpha := paintColour(op.Col)
	q := func(v float64) float64 { return math.Floor(v*sc*4+0.5) / 4 }
	ax, ay, bx, by := q(vis[0]-x0), q(vis[1]-y0), q(vis[0]+vis[2]-x0), q(vis[1]+vis[3]-y0)
	bx, by = max(bx, ax+0.25), max(by, ay+0.25)
	src := cutSource(op.S, op.D, vis)
	for y := int(math.Ceil(ay*z - 0.5)); float64(y)+0.5 < by*z; y++ {
		for x := int(math.Ceil(ax*z - 0.5)); float64(x)+0.5 < bx*z; x++ {
			u := (src[0] + src[2]*((float64(x)+0.5)/z-ax)/(bx-ax)) * fx
			v := (src[1] + src[3]*((float64(y)+0.5)/z-ay)/(by-ay)) * fy
			c := tex.NRGBAAt(max(0, min(tex.Bounds().Dx()-1, int(math.Floor(u+1e-6)))), max(0, min(tex.Bounds().Dy()-1, int(math.Floor(v+1e-6)))))
			if op.F&quadGray != 0 {
				g := uint8(grayed(uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)))
				c.R, c.G, c.B = g, g, g
			}
			gpuBlend(img, x, y, c, rgb, alpha)
		}
	}
	return true
}

func gpuNineOps(c, t int, x, y, w, h, m, sm, size float64, extra ...string) []string {
	var out []string
	xs, ys, us := []float64{x, x + m, x + w - m, x + w}, []float64{y, y + m, y + h - m, y + h}, []float64{0, sm, size - sm, size}
	for j := range 3 {
		for i := range 3 {
			out = append(out, paintQuadOp(c, t, fmt.Sprintf("%g,%g,%g,%g", xs[i], ys[j], xs[i+1]-xs[i], ys[j+1]-ys[j]),
				fmt.Sprintf("%g,%g,%g,%g", us[i], us[j], us[i+1]-us[i], us[j+1]-us[j]), extra...))
		}
	}
	return out
}

// Quads of any size, place and part come out where the renderer has them, whether the conversion
// saw the part or not.
func TestGPUQuads(t *testing.T) {
	ops := []string{
		paintQuadOp(3, 0, "100,100,32,32", "0,0,16,16"),
		paintQuadOp(3, 0, "140,100.25,33.5,17", "0,0,16,16", `"col":2147483647`), // half alpha
		paintQuadOp(3, 0, "180,100,16,16", "16,0,-16,16"),
		paintQuadOp(3, 0, "200,100,16,16", "0,16,16,-16"),
		paintQuadOp(3, 0, "220,100,8,24", "4,4,8,8"),
		paintQuadOp(3, 0, "240,100,16,16", "0,0,16,16", `"f":2`),
		paintQuadOp(3, 0, "260,100,16,16", "0,0,16,16", `"col":4278255615`), // yellow
	}
	ops = append(ops, gpuNineOps(3, 1, 100, 140, 60.5, 30, 2, 2, 8)...)
	ops = append(ops, gpuNineOps(3, 1, 170, 140, 20, 11.75, 3, 1.5, 8)...) // borders inside texels
	ops = append(ops, paintQuadOp(3, 2, "200,140,300,3", "0,0,2,2", `"col":4290822336`), paintQuadOp(3, 3, "200,150,4,40", "0,0,4,4"))
	cuts := []string{
		paintQuadOp(3, 0, "100,200,32,32", "0,0,16,16", `"clip":[0,0,640,213]`),     // a scrolling panel's edge
		paintQuadOp(3, 0, "140,200,32,32", "0,0,16,16", `"clip":[0,207.5,640,360]`), // inside a texel
		paintQuadOp(3, 0, "180,200,13,32", "0,0,6.5,16"),                            // a bar part full
		paintQuadOp(3, 0, "200,200,16,16", "16,0,-16,16", `"clip":[205,0,640,360]`),
		paintQuadOp(3, 0, "220,200,16,16", "2,3,5,7"), // both ways
	}
	cuts = append(cuts, gpuNineOps(3, 1, 240, 200, 50, 30, 2, 2, 8, `"clip":[0,0,640,229]`)...)
	tex := []string{"page 16 16", "frame 8 8", "flat 2 2", "bands 4 4"}
	seen, frame := paintFrame(tex, ops, drawnImage("page")), paintFrame(tex, append(slices.Clone(ops), cuts...), drawnImage("page"))
	c, gs, _ := gpuScreen(t, seen, frame)
	// Colours a cut both ways is put together from are of 16 steps.
	lib := paintPack()
	var both []gpuShown
	for _, g := range gs {
		if g.x < 120 || g.x >= 136 || g.y < 100 || g.y >= 116 {
			both = append(both, g)
		}
	}
	noBoth := paintFrame(tex, append(append(slices.Clone(ops), cuts[:4]...), cuts[5:]...), drawnImage("page"))
	compareGPU(t, lib, noBoth, both)
	if len(both) == len(gs) {
		t.Error("the part cut both ways is not drawn")
	}
	if len(c.Missing) > 0 {
		t.Errorf("missing %v", c.Missing)
	}
}

// Any colour is right within two steps where it is not faint.
func TestGPUColours(t *testing.T) {
	g := &gpuAtlas{Solid: map[uint32]rune{}}
	for i := range 4096 {
		g.Grid = append(g.Grid, rune(i))
	}
	for _, c := range []uint32{0x17171C, 0x000008, 0xF7F7F8, 0x080808, 0x5A5A5B, 0xE23B3B, 0x91A2C4} {
		for _, alpha := range []uint8{255, 200, 115, 80} {
			var out [3]float64
			left := 1.0
			for _, l := range g.solids(c, alpha) {
				a := float64(l.alpha) / 255
				for k := range 3 {
					out[k] = out[k]*(1-a) + a*float64((int(l.r)>>(8-4*k)&15)*17)
				}
				left *= 1 - a
			}
			if a := float64(alpha) / 255; math.Abs(1-left-a) > 0.01 {
				t.Errorf("%06x at %d: alpha %v", c, alpha, 1-left)
			}
			for k := range 3 {
				if w := float64(c>>(16-8*k)&255) * float64(alpha) / 255; math.Abs(out[k]-w) > 2.2 {
					t.Errorf("%06x at %d: %v of %v", c, alpha, out[k], w)
				}
			}
		}
	}
}

// A picture larger than a glyph may be is several that meet; one too large is made smaller.
func TestGPULarge(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 600, 300))
	for i := range img.Pix {
		img.Pix[i] = uint8(i*7%250) | 1
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	m := gpuPrepare(&uiTexture{}, img, nil, nil, gpuSeenMax, true)
	if len(m.rects) != 6 || m.t.W != 600 {
		t.Fatalf("%d parts %v", len(m.rects), m.rects)
	}
	for i, k := range m.rects {
		m.t.Rects[k] = rune(i + 1)
	}
	ps, ok := m.t.pieces([4]float64{0, 0, 600, 300}, [4]float64{10, 10, 60, 30})
	area := 0.0
	for _, p := range ps {
		area += (p.x1 - p.x0) * (p.y1 - p.y0)
	}
	if !ok || len(ps) != 6 || math.Abs(area-1800) > 1e-6 {
		t.Errorf("%v %v", ok, ps)
	}
	if m := gpuPrepare(&uiTexture{}, img, nil, nil, 128, true); m.t.W != 128 || m.t.H != 64 || m.t.FW != 600 || len(m.rects) != 1 {
		t.Errorf("made %dx%d of %d, %d parts", m.t.W, m.t.H, m.t.FW, len(m.rects))
	}
}

// Letters stand at the renderer's places at any size, shadows first; the glyphs are in paint
// order with the pictures; click areas are on every line they reach.
func TestGPUText(t *testing.T) {
	text := func(h, sh string, gs string, extra string) string {
		return `{"o":"t","c":3,"face":"default","h":` + h + `,"sh":` + sh + `,"g":[` + gs + `]` + extra + `}`
	}
	frame := paintFrame([]string{"page 16 16"}, []string{
		paintQuadOp(3, 0, "100,100,32,32", "0,0,16,16"),
		text("6.4", "0.8", `[65,110.4,120.25,6.4,4294967295,0],[66,116.8,120.25,6.4,4278190335,2]`, ""),
		paintQuadOp(3, 0, "100,150,32,32", "0,0,16,16"),
	}, drawnImage("page"))
	c, gs, at := gpuScreen(t, "", frame)
	var got []string
	for _, g := range gs {
		got = append(got, fmt.Sprintf("%d %v,%v %v %06x", g.mode, g.x, g.y, g.w, g.rgb))
	}
	s := 6.4 / 8
	top := 0.0
	if at.gpu.Tall {
		top = 3 * s
	}
	q := func(v float64) float64 { return math.Floor(v*4+0.5) / 4 }
	want := []string{"1 0,0 32 ffffff",
		fmt.Sprintf("2 %v,%v 6.375 3f3f3f", q(10.4+0.8), q(20.25+0.8+top)), fmt.Sprintf("4 %v,%v 6.375 3f0000", q(16.8+0.8), q(20.25+0.8+top)),
		fmt.Sprintf("2 %v,%v 6.375 ffffff", q(10.4), q(20.25+top)), fmt.Sprintf("4 %v,%v 6.375 ff0000", q(16.8), q(20.25+top)),
		"1 0,50 32 ffffff"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(c.Lines) != (260+uiRow-1)/uiRow {
		t.Errorf("%d lines", len(c.Lines))
	}
}

// A kept conversion draws the same line.
func TestGPUKept(t *testing.T) {
	frame := paintFrame([]string{"page 16 16"}, []string{paintQuadOp(3, 0, "100,100,32,32", "0,0,16,16")}, drawnImage("page"))
	_, _, at := gpuScreen(t, "", frame)
	data, err := EncodeResult(&Result{Draw: at})
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecodeResult(data, func() ([]*Source, *Source) { return nil, nil })
	if err != nil || !back.Draw.GPU() {
		t.Fatal(err)
	}
	a, _ := json.Marshal(at.gpu.Page)
	b, _ := json.Marshal(back.Draw.gpu.Page)
	if len(back.Draw.gpu.Tex) != len(at.gpu.Tex) || !bytes.Equal(a, b) || back.Draw.gpu.Tex["textures/page"].Rects[gpuKey{0, 0, 256, 256}] == 0 {
		t.Error("not the same glyphs")
	}
}

// TestGPUFrames draws every kept answer of the layout helper (DELTA_GPU_FRAMES: folders with a
// *_frame.json, as DELTA_JSONUI_DUMP writes them, and its *_req.json) with the glyphs a
// conversion that saw only every second of them makes, and compares it with the paint list.
// DELTA_UI_PACK and DELTA_UI_GAME are the packs; DELTA_GPU_ENGINE a folder of <name>.png, the
// renderer's own pictures at two pixels a GUI pixel, to measure against; DELTA_GPU_OUT where the
// drawn screens go.
func TestGPUFrames(t *testing.T) {
	root, packDir, gameDir := os.Getenv("DELTA_GPU_FRAMES"), os.Getenv("DELTA_UI_PACK"), os.Getenv("DELTA_UI_GAME")
	files, _ := filepath.Glob(filepath.Join(root, "*", "*_frame.json"))
	if root == "" || packDir == "" || gameDir == "" || len(files) == 0 {
		t.Skip("DELTA_GPU_FRAMES, DELTA_UI_PACK and DELTA_UI_GAME not set")
	}
	pack, err := ReadDir(packDir)
	if err != nil {
		t.Fatal(err)
	}
	game, err := ReadDir(gameDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DELTA_JSONUI_PAINT", "")
	slices.Sort(files)
	read := func(f string) (string, *DrawData) {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		// The dump has the textures by their fields' names.
		var fr map[string]any
		if err := json.Unmarshal(raw, &fr); err != nil {
			t.Fatal(f, err)
		}
		if p, ok := fr["paint"].(map[string]any); ok {
			for i, tex := range p["tex"].([]any) {
				if m, ok := tex.(map[string]any); ok {
					p["tex"].([]any)[i] = []any{m["Ref"], m["FS"], m["W"], m["H"]}
				}
			}
		}
		out, _ := json.Marshal(fr)
		var req struct {
			Globals     map[string]any
			Collections map[string][]map[string]any
		}
		raw, _ = os.ReadFile(strings.Replace(f, "_frame.json", "_req.json", 1))
		json.Unmarshal(raw, &req)
		d := &DrawData{GPU: true, Toggles: map[string]bool{}, Scroll: map[string]int{}}
		d.Title, _ = req.Globals["#title_text"].(string)
		d.Body, _ = req.Globals["#form_text"].(string)
		for _, r := range req.Collections["form_buttons"] {
			tx, _ := r["#form_button_text"].(string)
			im, _ := r["#form_button_texture"].(string)
			d.Buttons = append(d.Buttons, FormButtonIn{Text: tx, Image: im})
		}
		return string(out), d
	}
	lib := loadUILibOn(game, []*Source{pack})
	lib.gpuNeed = &gpuNeed{}
	for i, f := range files {
		if i%2 == 0 {
			frame, d := read(f)
			fakeHelper(t, frame, "state", "paint")
			lib.layoutAt(d, 1)
		}
	}
	b := &builder{in: &Input{Packs: []*Source{pack}, GameUI: game}, files: map[string][]byte{}, res: &Result{}, uiLib: lib}
	at := &DrawAtlas{lib: lib, icons: true}
	sizes, _, bound := staticImageSizesDirs(lib, []float64{1})
	b.writeFaces()
	b.gpuMenus(at, sizes, bound)
	if !at.GPU() {
		t.Fatal("no glyphs")
	}
	lib.gpuNeed = nil
	bytesOf, runes, texels := 0, 0, 0
	for n, f := range b.files {
		if strings.Contains(n, "/ui/g") || strings.Contains(n, "/font/g") {
			bytesOf += len(f)
			if c, err := png.DecodeConfig(bytes.NewReader(f)); err == nil {
				texels += c.Width * c.Height
			}
		}
	}
	fs := newGPUFontSim(t, b.files)
	for _, m := range fs.glyph {
		runes += len(m)
	}
	t.Logf("%d pictures, %d glyphs in %d sheets, %d characters, %d KB of files, %d MB as pixels", len(at.gpu.Tex), at.gpu.Glyphs, at.gpu.Sheets, runes, bytesOf>>10, texels>>18)
	for _, f := range files {
		name := filepath.Base(filepath.Dir(f))
		frame, d := read(f)
		fakeHelper(t, frame, "state", "paint")
		dl := lib.layoutGPU(d)
		if dl == nil {
			t.Errorf("%s: not laid out", name)
			continue
		}
		c := at.Compile(dl)
		gs := fs.decode(t, c)
		size, n := 0, 0
		for _, l := range c.Lines {
			for _, r := range l {
				size += len(r.Text) + 45
				n++
			}
		}
		const z = 2
		ox, oy := float64(dl.X0), float64(dl.Y0)
		one := *dl
		g := *dl.gpu
		g.scale, one.gpu = 1, &g
		if dl.gpu.scale != 1 { // and at the renderer's own size
			one.W, one.H = round(float64(dl.W)/dl.gpu.scale), round(float64(dl.H)/dl.gpu.scale)
			gs = fs.decode(t, at.Compile(&one))
		}
		got := image.NewNRGBA(image.Rect(0, 0, one.W*z, one.H*z))
		want := image.NewNRGBA(got.Rect)
		for i := 3; i < len(got.Pix); i += 4 {
			got.Pix[i], want.Pix[i] = 255, 255
		}
		var fr perlinFrame
		json.Unmarshal([]byte(frame), &fr)
		var pictures []gpuShown
		for _, g := range gs {
			if g.mode == gpuPicture || g.mode == gpuTinted {
				pictures = append(pictures, g)
			}
		}
		for _, it := range dl.gpu.items {
			for _, op := range it.ops {
				if vis, _ := cutRect(op.D, op.Clip); op.O == paintQuad && !(vis[0] <= 0 && vis[1] <= 0 && vis[0]+vis[2] >= uiCanvasW && vis[1]+vis[3] >= uiCanvasH) {
					gpuExpect(want, lib, fr.Paint, op, ox, oy, 1, z)
				}
			}
		}
		gpuDraw(got, pictures, z)
		bad := gpuDiff(got, want, 9)
		if dir := os.Getenv("DELTA_GPU_OUT"); dir != "" && bad > 0.2 {
			os.MkdirAll(dir, 0o755)
			for s, im := range map[string]*image.NRGBA{"_got": got, "_want": want} {
				var buf bytes.Buffer
				encodePNG(&buf, im)
				os.WriteFile(filepath.Join(dir, name+s+".png"), buf.Bytes(), 0o644)
			}
		}
		line := fmt.Sprintf("%-18s scale %.3f %dx%d, %d runs, about %d KB, %d glyphs, %.2f%% of the pictures' pixels off", name, dl.gpu.scale, dl.W, dl.H, n, size>>10, len(gs), bad)
		if bad > 6 {
			t.Errorf("%s", line)
		}
		for i := range got.Pix {
			got.Pix[i] = 0
			if i%4 == 3 {
				got.Pix[i] = 255
			}
		}
		gpuDraw(got, gs, z)
		if dir := os.Getenv("DELTA_GPU_ENGINE"); dir != "" {
			if data, err := os.ReadFile(filepath.Join(dir, name+".png")); err == nil {
				if src, err := png.Decode(bytes.NewReader(data)); err == nil {
					eng := toNRGBA(toNRGBA(src).SubImage(image.Rect(dl.X0*z, dl.Y0*z, (dl.X0+one.W)*z, (dl.Y0+one.H)*z)))
					line += fmt.Sprintf(", %.2f%% off the renderer's picture", gpuDiff(got, eng, 24))
				}
			}
		}
		if dir := os.Getenv("DELTA_GPU_OUT"); dir != "" {
			os.MkdirAll(dir, 0o755)
			var buf bytes.Buffer
			encodePNG(&buf, got)
			os.WriteFile(filepath.Join(dir, name+".png"), buf.Bytes(), 0o644)
		}
		t.Log(line, c.Missing)
	}
}

// gpuDiff is the share of pixels, in percent, that differ by more than tol in a channel.
func gpuDiff(a, b *image.NRGBA, tol int) float64 {
	n, bad := 0, 0
	for i := 0; i+3 < len(a.Pix) && i+3 < len(b.Pix); i += 4 {
		n++
		for k := range 3 {
			if abs(int(a.Pix[i+k])-int(b.Pix[i+k])) > tol {
				bad++
				break
			}
		}
	}
	return 100 * float64(bad) / float64(max(1, n))
}
