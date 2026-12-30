package javapack

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"
)

// paintFrame is a made frame with controls (helperControls' lines, the first of them control 3)
// and a paint list over the textures tex ("name w h") with these ops.
func paintFrame(tex []string, ops []string, controls ...string) string {
	var ts []string
	for _, t := range tex {
		f := strings.Fields(t)
		ts = append(ts, fmt.Sprintf(`["textures/%s","InUserPackage",%s,%s]`, f[0], f[1], f[2]))
	}
	var draws []string
	for i := range controls {
		draws = append(draws, fmt.Sprint(i+3))
	}
	frame := helperControls(controls...)
	return frame[:len(frame)-1] + `,"draws":[` + strings.Join(draws, ",") + `],"paint":{"w":640,"h":360,"gs":1,"tex":[` +
		strings.Join(ts, ",") + `],"ops":[` + strings.Join(ops, ",") + `]}}`
}

// paintQuadOp is a quad of control c from texture t: its rect, source and extra keys.
func paintQuadOp(c, t int, d, s string, extra ...string) string {
	return fmt.Sprintf(`{"o":"q","c":%d,"t":%d,"d":[%s],"s":[%s]%s}`, c, t, d, s, strings.Join(append([]string{""}, extra...), ","))
}

func drawnImage(tex string) string {
	return `2|` + tex + `|image|100,100,10,10|"props":{"texture":"textures/` + tex + `"}`
}

// paintPack has a nine-slice "frame" (8x8, borders 2, red round a blue middle), a picture whose
// texels all differ ("page", 16x16), one of one colour ("flat") and one that only changes down
// ("bands", 4x4).
func paintPack() *uiLib {
	frame := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	page := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	bands := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := range 16 {
		for x := range 16 {
			page.SetNRGBA(x, y, color.NRGBA{uint8(x * 16), uint8(y * 16), 0, 255})
			if x < 8 && y < 8 {
				c := color.NRGBA{0, 0, 255, 255}
				if x < 2 || x >= 6 || y < 2 || y >= 6 {
					c = color.NRGBA{255, 0, 0, 255}
				}
				frame.SetNRGBA(x, y, c)
			}
			if x < 4 && y < 4 {
				bands.SetNRGBA(x, y, color.NRGBA{0, uint8(y * 60), 0, 255})
			}
		}
	}
	png := func(img *image.NRGBA) []byte {
		var b strings.Builder
		if encodePNG(&b, img) != nil {
			panic("png")
		}
		return []byte(b.String())
	}
	return loadUILib([]*Source{{files: map[string][]byte{
		"ui/server_form.json": []byte(`{"namespace":"server_form","long_form":{"type":"panel","size":[200,100]}}`),
		"textures/frame.png":  png(frame), "textures/frame.json": []byte(`{"nineslice_size":2}`),
		"textures/page.png": png(page), "textures/bands.png": png(bands),
		"textures/flat.png": solidPNG(2, 2, color.NRGBA{10, 20, 30, 255}),
	}}})
}

func paintDraw(t *testing.T, frame string) *DrawList {
	t.Helper()
	t.Setenv("DELTA_JSONUI_PAINT", "")
	got := fakeHelper(t, frame, "state", "paint")
	dl, ok := paintPack().layoutAt(&DrawData{Title: "t"}, 1)
	if !ok {
		t.Fatalf("not drawn: %v", dl.Missing)
	}
	if req := (*got)[0]; req["paint"] == nil {
		t.Fatalf("no paint list asked for: %v", req)
	}
	return dl
}

// drawn is the list's pictures in draw order, as "tex x,y,w,h" on the canvas.
func drawn(dl *DrawList) []string {
	var out []string
	for _, op := range dl.Ops {
		if op < 0 {
			out = append(out, "text")
			continue
		}
		im := dl.Images[op]
		s := fmt.Sprintf("%s %d,%d,%d,%d", strings.ReplaceAll(im.Tex, paintFillMark, " fill "), im.X+dl.X0, im.Y+dl.Y0, im.W, im.H)
		if im.Tint != 0 {
			s += fmt.Sprintf(" %06x", im.Tint)
		}
		if im.cut {
			s += " cut"
			if im.whole != nil {
				s += fmt.Sprintf("(%s %d,%d,%d,%d)", im.whole.Tex, im.whole.X+dl.X0, im.whole.Y+dl.Y0, im.whole.W, im.whole.H)
			}
		}
		out = append(out, s)
	}
	return out
}

func wantDrawn(t *testing.T, dl *DrawList, want ...string) {
	t.Helper()
	if got := drawn(dl); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("drawn:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// With the variable at 0, or with a helper that does not name it, no paint list is asked for.
func TestPaintAskedFor(t *testing.T) {
	frame := helperControls("2|page|image|100,100,200,100|\"props\":{\"texture\":\"textures/page\"}")
	for _, c := range []struct {
		env      string
		features []string
	}{{"0", []string{"state", "paint"}}, {"", []string{"state"}}, {"", []string{"paint"}}} {
		t.Setenv("DELTA_JSONUI_PAINT", c.env)
		got := fakeHelper(t, frame, c.features...)
		paintPack().layoutAt(&DrawData{Title: "t"}, 1)
		if (*got)[0]["paint"] != nil {
			t.Errorf("asked with %q %v", c.env, c.features)
		}
	}
}

// Quads become pictures: the part by crop, mirrored, grey, faded and tinted, in paint order.
func TestPaintQuads(t *testing.T) {
	dl := paintDraw(t, paintFrame([]string{"page 16 16"}, []string{
		paintQuadOp(3, 0, "100,100,32,32", "0,0,16,16"),
		paintQuadOp(4, 0, "100,140,16,16", "0,8,8,8", `"col":2147549183`), // half alpha, yellow
		paintQuadOp(5, 0, "120,140,16,16", "16,0,-16,16", `"f":2`),
		paintQuadOp(6, 0, "140,140,8,8", "4,4,8,8"),
	}, drawnImage("page"), drawnImage("page"), drawnImage("page"), "0|outside|image|0,0,10,10|\"props\":{\"texture\":\"textures/page\"}"))
	wantDrawn(t, dl,
		"textures/page 100,100,32,32",
		"textures/page#c0,8,8,16#a50 100,140,16,16 ffff00",
		"textures/page#m1#g 120,140,16,16",
	) // the control outside the form is not Go's to draw
}

// A nine-slice's quads are one nine-slice picture again, its borders from the quads: with a
// base_size or at another scale the slice is scaled.
func TestPaintNineSlice(t *testing.T) {
	nine := func(c int, x, y, w, h int, m, sm, size float64) []string {
		var out []string
		xs := []float64{float64(x), float64(x) + m, float64(x+w) - m, float64(x + w)}
		ys := []float64{float64(y), float64(y) + m, float64(y+h) - m, float64(y + h)}
		us := []float64{0, sm, size - sm, size}
		for j := range 3 {
			for i := range 3 {
				out = append(out, paintQuadOp(c, 0, fmt.Sprintf("%g,%g,%g,%g", xs[i], ys[j], xs[i+1]-xs[i], ys[j+1]-ys[j]),
					fmt.Sprintf("%g,%g,%g,%g", us[i], us[j], us[i+1]-us[i], us[j+1]-us[j])))
			}
		}
		return out
	}
	ops := append(nine(3, 100, 100, 60, 30, 2, 2, 8), nine(4, 100, 140, 60, 30, 3, 3, 8)...)
	ops = append(ops, nine(5, 100, 180, 60, 30, 4, 2, 8)...)
	dl := paintDraw(t, paintFrame([]string{"frame 8 8"}, ops, drawnImage("frame"), drawnImage("frame"), drawnImage("frame")))
	wantDrawn(t, dl,
		"textures/frame 100,100,60,30",
		"textures/frame#n3,3,3,3 100,140,60,30", // the control's own nineslice_size
		"textures/frame#s200 100,180,60,30",     // borders drawn twice their texels
	)
}

// A scrolling panel's clip that cuts a nine-slice's bottom is cut as today: the frame without as
// much of that border.
func TestPaintNineSliceCut(t *testing.T) {
	// 60x30 at 100,100, cut at y 129: the bottom row keeps one of its two pixels.
	var ops []string
	xs, ys := []int{100, 102, 158, 160}, []int{100, 102, 128, 130}
	s := []int{0, 2, 6, 8}
	for j := range 3 {
		for i := range 3 {
			d := fmt.Sprintf("%d,%d,%d,%d", xs[i], ys[j], xs[i+1]-xs[i], ys[j+1]-ys[j])
			op := paintQuadOp(3, 0, d, fmt.Sprintf("%d,%d,%d,%d", s[i], s[j], s[i+1]-s[i], s[j+1]-s[j]))
			if j == 2 {
				op = paintQuadOp(3, 0, d, fmt.Sprintf("%d,6,%d,2", s[i], s[i+1]-s[i]), `"clip":[0,0,640,129]`)
			}
			ops = append(ops, op)
		}
	}
	dl := paintDraw(t, paintFrame([]string{"frame 8 8"}, ops, drawnImage("frame")))
	wantDrawn(t, dl, "textures/frame#c0,0,8,7#n2,2,2,1 100,100,60,29 cut(textures/frame 100,100,60,29)")
}

// A picture the clip cuts is its part; the whole quad stands in until that has glyphs.
func TestPaintClippedPicture(t *testing.T) {
	dl := paintDraw(t, paintFrame([]string{"page 16 16"}, []string{
		paintQuadOp(3, 0, "100,100,16,16", "0,0,16,16", `"clip":[0,0,640,112]`),
		paintQuadOp(4, 0, "100,140,16,4", "0,0,16,4", `"u":[100,140,16,16,0,0,16,16]`),
	}, drawnImage("page"), drawnImage("page")))
	wantDrawn(t, dl,
		"textures/page#c0,0,16,12 100,100,16,12 cut(textures/page 100,100,16,16)",
		"textures/page#c0,0,16,4 100,140,16,4 cut", // a quarter shows: nothing stands in
	)
}

// Tiles and pictures of one colour, and the parts that only change one way, are bars of colour
// of any size; a gradient op is bars too.
func TestPaintBars(t *testing.T) {
	dl := paintDraw(t, paintFrame([]string{"flat 2 2", "bands 4 4"}, []string{
		paintQuadOp(3, 0, "100,100,50,20", "0,0,2,2"),
		paintQuadOp(4, 1, "100,140,4,4", "0,0,4,4"),
		paintQuadOp(4, 1, "104,140,4,4", "0,0,4,4"),
		`{"o":"f","c":5,"d":[100,160,30,1],"col":4278255360}`,
		`{"o":"g","c":6,"d":[100,170,10,2],"col":4278190335,"col2":4294901760,"dir":"y"}`,
	}, drawnImage("flat"), drawnImage("bands"), "2|u|label|100,160,30,10|", "2|g|custom|100,170,10,2|"))
	wantDrawn(t, dl,
		"textures/flat fill 255 100,100,50,20 0a141e",
		"textures/bands fill 255 100,140,4,1 010101",
		"textures/bands fill 255 100,141,4,1 003c00",
		"textures/bands fill 255 100,142,4,1 007800",
		"textures/bands fill 255 100,143,4,1 00b400",
		"textures/bands fill 255 104,140,4,1 010101",
		"textures/bands fill 255 104,141,4,1 003c00",
		"textures/bands fill 255 104,142,4,1 007800",
		"textures/bands fill 255 104,143,4,1 00b400",
		" fill 255 100,160,30,1 00ff00",
		" fill 255 100,170,10,1 bf0040",
		" fill 255 100,171,10,1 4000bf",
	)
	// The bars compile: a fill's glyphs are the bar glyphs of its alpha, line by line.
	a := &DrawAtlas{alphas: []uint8{255}, bars: map[barKey]glyphRef{}}
	for off := range uiRow {
		for n := 1; off+n <= uiRow; n++ {
			for lw := range 8 {
				a.bars[barKey{off, n, lw, 255}] = glyphRef{'x', 1<<lw + 1}
			}
		}
	}
	es := a.fillEmits(DrawImage{X: 3, Y: 7, W: 5, H: 4}, 250, 1)
	if len(es) != 4 || es[0].row != 0 || es[0].skip != 7 || es[0].h != 2 || es[0].x != 3 || es[1].x != 7 || es[2].row != 1 || es[2].h != 2 {
		for _, e := range es {
			t.Errorf("%+v", *e)
		}
	}
}

// Pictures of the client's own, which the helper has no file of, are drawn from the controls in
// their place in the paint order; what the helper paints under a control Go hides is not.
func TestPaintOwnPictures(t *testing.T) {
	frame := paintFrame([]string{"page 16 16"}, []string{
		paintQuadOp(3, 0, "100,100,32,32", "0,0,16,16"),
		paintQuadOp(5, 0, "100,140,16,16", "0,0,16,16"),
	}, drawnImage("page"), "2|apple|image|100,100,30,16|\"props\":{\"texture\":\"textures/items/apple\"}", drawnImage("page"))
	dl := paintDraw(t, frame)
	wantDrawn(t, dl, "textures/page 100,100,32,32", "textures/items/apple 100,100,30,16", "textures/page 100,140,16,16")
}

// The conversion's pass notes a paint list's pictures at their sizes and paints the screen again
// for the other scales of text it can be shown at.
func TestPaintSeen(t *testing.T) {
	seen := map[string]map[[2]int]bool{}
	addPainted(seen, &uiLib{}, &DrawList{Images: []DrawImage{
		{Tex: "textures/page", W: 30, H: 20}, {Tex: "textures/flat" + paintFillMark + "128", W: 9, H: 9}, {Tex: seenPic, W: 16, H: 16}}})
	if !seen["textures/page"][[2]int{30, 20}] || !seen["textures/flat"+paintFillMark+"128"][[2]int{}] || !seen[iconBoxKey][[2]int{16, 16}] {
		t.Errorf("seen %v", seen)
	}
}

// Bars are made at 255 and at alphas spread over the ones the pictures have.
func TestBarAlphas(t *testing.T) {
	got := barAlphas(map[uint8]bool{255: true, 40: true, 200: true, 204: true, 210: true, 215: true, 220: true, 225: true})
	has := func(a uint8) bool { return slices.Contains(got, a) }
	if len(got) != 6 || !has(255) || !has(40) {
		t.Errorf("alphas %v", got)
	}
}

// A base_size says how wide the borders are in the texture: 8 texels of a 32 pixel picture
// declared 16 are drawn 4 units wide.
func TestApplyBase(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			c := color.NRGBA{0, 0, 255, 255}
			if x < 8 || x >= 24 || y < 8 || y >= 24 {
				c = color.NRGBA{255, 0, 0, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	out := applyBase(img, [4]int{4, 4, 4, 4}, [2]float64{16, 16})
	if out.Bounds().Dx() != 16 || out.NRGBAAt(3, 8).R != 255 || out.NRGBAAt(4, 8).B != 255 || out.NRGBAAt(11, 8).B != 255 || out.NRGBAAt(12, 8).R != 255 {
		t.Errorf("size %v", out.Bounds())
	}
	if m := mirror(img, true, false); m.NRGBAAt(31, 0) != img.NRGBAAt(0, 0) {
		t.Error("not mirrored")
	}
}

// The rasterizer rounds each part of a frame on its own: a middle that ends a pixel past the far
// border's start is still one frame.
func TestPaintNineSliceRounded(t *testing.T) {
	var ops []string
	xs, ws := []int{100, 102, 157}, []int{2, 56, 2}
	ys, hs := []int{100, 102, 128}, []int{2, 26, 2}
	s := []int{0, 2, 6, 8}
	for j := range 3 {
		for i := range 3 {
			ops = append(ops, paintQuadOp(3, 0, fmt.Sprintf("%d,%d,%d,%d", xs[i], ys[j], ws[i], hs[j]),
				fmt.Sprintf("%d,%d,%d,%d", s[i], s[j], s[i+1]-s[i], s[j+1]-s[j])))
		}
	}
	dl := paintDraw(t, paintFrame([]string{"frame 8 8"}, ops, drawnImage("frame")))
	wantDrawn(t, dl, "textures/frame 100,100,59,30")
}
