package javapack

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// drawnGlyph is a character as a compiled screen draws it.
type drawnGlyph struct {
	r       rune
	x, line int
	run     DrawRun
}

// drawn walks a compiled screen's lines as the client does: spaces move, each font has its own
// advances.
func drawnGlyphs(c *Compiled, uni, ten int) []drawnGlyph {
	var out []drawnGlyph
	for li, l := range c.Lines {
		x := 0.0
		for _, run := range l {
			ts, unifont := textNormal, false
			switch name := strings.TrimPrefix(run.Font, Namespace+":"); {
			case strings.HasPrefix(name, "us"):
				ts = textSmall
			case strings.HasPrefix(name, "ul"):
				ts = textLarge
			case strings.HasPrefix(name, "un"):
				ts = withFace(textNormal, uni)
			case strings.HasPrefix(name, "ut"):
				ts = withFace(textNormal, ten)
			}
			for _, r := range run.Text {
				bold := 0.0
				if run.Bold {
					bold = 1
				}
				switch {
				case r >= spaceBase && r < spaceBase+10:
					x += float64(int(1)<<(r-spaceBase)) + bold
					continue
				case r >= spaceBase+16 && r < spaceBase+26:
					x += -float64(int(1)<<(r-spaceBase-16)) + bold
					continue
				}
				if r != ' ' {
					out = append(out, drawnGlyph{r, int(x + 0.5), li, run})
				}
				w := float64(runeAdvance(r, false, ts))
				if strings.HasPrefix(run.Font, Namespace+":pf") {
					h, _ := strconv.Atoi(strings.Split(strings.TrimPrefix(run.Font, Namespace+":pf"), "_")[0])
					w = float64(int(0.5+float64(runeAdvance(r, false, textNormal)-1)*float64(h)/8) + 1)
				}
				if _, ok := uiUniWidths()[r]; !ok && !glyphKnown(r) && r > 0x2000 && ts>>2 == 0 {
					unifont = true
					w = float64(unifontAdvance(r))
				}
				if unifont {
					bold /= 2
				}
				x += w + bold
			}
		}
	}
	return out
}

// paintOps draws hand-made paint text ops and compiles them.
func paintOps(t *testing.T, a *DrawAtlas, lib *uiLib, ops ...string) (*DrawList, *Compiled) {
	t.Helper()
	dl := &DrawList{W: 200, H: 45}
	for _, s := range ops {
		var op paintOp
		if err := json.Unmarshal([]byte(s), &op); err != nil {
			t.Fatal(err)
		}
		lib.paintText(dl, &paintList{}, &op)
	}
	return dl, a.Compile(dl)
}

// glyphList is a text op's "g": the text's letters at the pen positions of letter sheet glyphs,
// advancing as the game measures them.
func glyphList(text string, x, y, s float64, col uint32, flags int) string {
	var g []string
	for _, r := range text {
		if r != ' ' {
			g = append(g, string(mustJSON([]any{int(r), int(x), int(y), int(8 * s), col, flags})))
		}
		x += float64(runeAdvance(r, false, textNormal)) * s
	}
	return "[" + strings.Join(g, ",") + "]"
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

const white = uint32(0xFFFFFFFF)

// wantAt checks that the letters of text are drawn at the list's places (whole pixels).
func wantAt(t *testing.T, got []drawnGlyph, text string, x, s float64, lineNo int) {
	t.Helper()
	i := 0
	for _, r := range text {
		if r != ' ' {
			for i < len(got) && got[i].r != r {
				i++
			}
			if i == len(got) {
				t.Fatalf("%q: %q is not drawn (%+v)", text, r, got)
			}
			if got[i].x != int(x) || got[i].line != lineNo {
				t.Errorf("%q: %q at %d line %d, want %d line %d", text, r, got[i].x, got[i].line, int(x), lineNo)
			}
			i++
		}
		x += float64(runeAdvance(r, false, textNormal)) * s
	}
}

// Letters of the normal size where the list has them: one run, spaces between words, the
// client's shadow and the list's colour.
func TestPaintTextNormal(t *testing.T) {
	a, lib := &DrawAtlas{}, &uiLib{}
	_, c := paintOps(t, a, lib, `{"o":"t","face":"default","h":8,"sh":1,"g":`+glyphList("Hi there", 10, 12, 1, 0xFF00FF80, 0)+`}`)
	got := drawnGlyphs(c, 0, 0)
	wantAt(t, got, "Hi there", 10, 1, 1)
	run := got[0].run
	if run.Text == "" || !strings.Contains(run.Text, "Hi there") || run.Font != UIFont(3) || run.Color != 0x80FF00 || run.ShadowARGB() != 0xFF203F00 {
		t.Errorf("run %+v shadow %x", run, run.ShadowARGB())
	}
}

// Small text advances by parts of a pixel in the game: every letter still lands on the list's
// pixel.
func TestPaintTextSmallPositions(t *testing.T) {
	a, lib := &DrawAtlas{}, &uiLib{}
	text := "aaaaaaaaaa fluffy"
	_, c := paintOps(t, a, lib, `{"o":"t","face":"default","h":6,"sh":0.75,"g":`+glyphList(text, 4, 10, 0.75, white, 0)+`}`)
	got := drawnGlyphs(c, 0, 0)
	wantAt(t, got, text, 4, 0.75, 1)
	// The small font sits a pixel lower: a line's top plus 1 is its font at 0.
	if got[0].run.Font != SmallFont(0) {
		t.Errorf("font %s", got[0].run.Font)
	}
	if got[0].run.ShadowARGB() == 0 {
		t.Error("no shadow")
	}
}

// Alpha darkens the letters and stays on the shadow; a faint label is left out; italic,
// bold and unassigned markers.
func TestPaintTextStyles(t *testing.T) {
	a, lib := &DrawAtlas{}, &uiLib{}
	_, c := paintOps(t, a, lib,
		`{"o":"t","face":"default","h":8,"sh":1,"g":[[65,10,0,8,2164260863,1],[66,17,0,8,2164260863,1],[64272,40,0,8,4294967295,0]]}`,
		`{"o":"t","face":"default","h":8,"g":[[67,80,0,8,167772159,0]]}`,
		`{"o":"t","face":"default","h":8,"g":[[68,100,9,8,4294967295,2]]}`)
	got := drawnGlyphs(c, 0, 0)
	if len(got) != 3 {
		t.Fatalf("drawn %+v", got)
	}
	if r := got[0].run; r.Color != 0x808080 || !r.Bold || r.ShadowARGB() != 0x803F3F3F {
		t.Errorf("translucent run %+v %x", r, r.ShadowARGB())
	}
	if got[0].x != 10 || got[1].x != 17 {
		t.Errorf("bold letters at %d %d", got[0].x, got[1].x)
	}
	if r := got[2].run; !r.Italic || got[2].x != 100 || r.ShadowARGB() != 0 {
		t.Errorf("italic %+v at %d", r, got[2].x)
	}
}

// Tall letter cells (the game's own sheet) start three units above the line; a clip keeps a
// line cut by its last rows and drops one cut further, and a letter outside its sides.
func TestPaintTextTallAndClip(t *testing.T) {
	id := addFace([]byte("test tall letters"), func([]byte) *letterFace {
		return &letterFace{tall: true, adv: [3]map[rune]int{{}, {}, {}}}
	})
	a, lib := &DrawAtlas{}, &uiLib{letters: id}
	dl := &DrawList{}
	for _, s := range []string{
		`{"o":"t","h":8,"g":[[65,10,6,8,4294967295,0]]}`,
		`{"o":"t","h":8,"clip":[0,0,100,15],"g":[[66,10,6,8,4294967295,0]]}`,
		`{"o":"t","h":8,"clip":[0,0,100,13],"g":[[67,10,6,8,4294967295,0]]}`,
		`{"o":"t","h":8,"clip":[0,0,16,30],"g":[[68,10,6,8,4294967295,0],[69,30,6,8,4294967295,0]]}`,
	} {
		var op paintOp
		if err := json.Unmarshal([]byte(s), &op); err != nil {
			t.Fatal(err)
		}
		lib.paintText(dl, &paintList{}, &op)
	}
	var texts []string
	for _, x := range dl.Texts {
		if x.Y != 9 {
			t.Errorf("%q: line at %d", x.Text, x.Y)
		}
		texts = append(texts, x.Text)
	}
	if strings.Join(texts, "") != "ABD" {
		t.Fatalf("texts %q", texts)
	}
	_ = a
}

func sheetPNG(cells map[rune][2]int) []byte { // ink from column [0] to [1] of the rune's cell
	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for r, c := range cells {
		for x := c[0]; x <= c[1]; x++ {
			img.SetNRGBA(int(r&15)*16+x, int(r>>4&15)*16+8, color.NRGBA{255, 255, 255, 255})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

// Page glyphs (a wide label) start at their ink, half a pixel right of the pen less the page's
// empty columns; an empty cell of a page draws nothing; scripts no sheet has take the unifont.
func TestPaintTextPages(t *testing.T) {
	src := &Source{files: map[string][]byte{
		"font/glyph_00.png": sheetPNG(map[rune][2]int{'a': {4, 9}}),
		"font/glyph_21.png": sheetPNG(map[rune][2]int{'→': {1, 12}}),
	}}
	lib := &uiLib{packSrc: []*Source{src}}
	_, _, lib.uni = facesOf(nil, []*Source{src})
	a := &DrawAtlas{}
	// Quads: 'a' ink 4 columns in (2 px), the arrow 1 column (0.5 px); U+2190 is empty in its
	// page; U+4E2D has no page here.
	_, c := paintOps(t, a, lib, `{"o":"t","h":8,"g":[[97,19,18,8,4294967295,4],[8594,40,18,8,4294967295,4],[8592,60,18,8,4294967295,4],[20013,80,18,8,4294967295,4]]}`)
	got := drawnGlyphs(c, lib.uni, 0)
	if len(got) != 3 {
		t.Fatalf("drawn %+v", got)
	}
	if got[0].x != 21 || got[0].run.Font != uniFont(0) || got[1].x != 41 || got[1].run.Font != uniFont(0) {
		t.Errorf("sheet letters %+v %+v", got[0], got[1])
	}
	// The unifont's CJK starts at its cell's edge.
	if got[2].x != 80 || got[2].run.Font != UIFont(0) || got[2].line != 2 {
		t.Errorf("unifont %+v", got[2])
	}
	// The pack needs the page letter no sheet has.
	if p := lib.paintPlan(); p == nil || p.Chars != "\u2190\u4e2d" && p.Chars != "\u4e2d" {
		t.Errorf("plan %+v", p)
	}
}

// Icons are pictures of their cell at the quad's place and size, the shadow a darkened copy
// under them.
func TestPaintTextIcons(t *testing.T) {
	lib := &uiLib{textures: map[string]*uiTexture{"font/glyph_e1": {data: sheetPNG(map[rune][2]int{0xE101: {0, 15}}), rank: 2}}}
	dl := &DrawList{}
	var op paintOp
	if err := json.Unmarshal([]byte(`{"o":"t","h":8,"sh":1,"g":[[57601,30,5,16,4294967295,8]]}`), &op); err != nil {
		t.Fatal(err)
	}
	lib.paintText(dl, &paintList{}, &op)
	if len(dl.Images) != 2 || len(dl.Ops) != 2 {
		t.Fatalf("images %+v", dl.Images)
	}
	sh, im := dl.Images[0], dl.Images[1]
	if im.Tex != "font/glyph_e1#c16,0,32,16" || im.X != 30 || im.Y != 5 || im.W != 16 || im.H != 16 || im.Tint != 0 {
		t.Errorf("icon %+v", im)
	}
	if sh.Tex != im.Tex || sh.X != 31 || sh.Y != 6 || sh.Tint != 0x3F3F3F {
		t.Errorf("shadow %+v", sh)
	}
}

// A size the client has no font of takes the pack's font of that height when it has one, else
// the nearest size, the line kept in the middle of its place; obfuscated text takes the fonts
// without pictures.
func TestPaintTextSizesAndObfuscated(t *testing.T) {
	lib := &uiLib{}
	op := `{"o":"t","h":16,"sh":2,"g":` + glyphList("Big", 40, 9, 2, white, 0) + `}`
	_, c := paintOps(t, &DrawAtlas{}, lib, op)
	got := drawnGlyphs(c, 0, 0)
	if len(got) < 3 {
		t.Fatalf("drawn %+v", got)
	}
	main := got[len(got)-3:]
	if main[0].run.Font[:len(Namespace)+3] != Namespace+":ul" || main[0].x <= 40 {
		t.Errorf("nearest size %+v", main[0])
	}
	p := lib.paintPlan()
	if p == nil || len(p.Sizes) != 1 || p.Sizes[0] != 16 {
		t.Fatalf("plan %+v", p)
	}
	_, c = paintOps(t, &DrawAtlas{paint: p}, lib, op)
	got = drawnGlyphs(c, 0, 0)
	// Its shadow is 2 pixels off: letters of its own, drawn first.
	if len(got) != 6 {
		t.Fatalf("drawn %+v", got)
	}
	for _, g := range got {
		if !strings.HasPrefix(g.run.Font, Namespace+":pf16_") {
			t.Errorf("font %s", g.run.Font)
		}
	}
	bySize := map[uint32][]int{}
	for _, g := range got {
		bySize[g.run.Color] = append(bySize[g.run.Color], g.x)
	}
	if x := bySize[0xFFFFFF]; len(x) != 3 || x[0] != 40 || x[1] != 40+2*runeAdvance('B', false, 0) {
		t.Errorf("letters at %v", x)
	}
	if x := bySize[0x3F3F3F]; len(x) != 3 || x[0] != 42 {
		t.Errorf("shadow at %v", x)
	}

	lib = &uiLib{}
	obf := `{"o":"t","h":8,"g":` + glyphList("ab", 10, 9, 1, white, 16) + `}`
	_, c = paintOps(t, &DrawAtlas{}, lib, obf)
	if got := drawnGlyphs(c, 0, 0); got[0].run.Obfuscated {
		t.Error("obfuscated without fonts for it")
	}
	p = lib.paintPlan()
	if p == nil || !p.Obf {
		t.Fatalf("plan %+v", p)
	}
	_, c = paintOps(t, &DrawAtlas{paint: p}, lib, obf)
	if got := drawnGlyphs(c, 0, 0); !got[0].run.Obfuscated || got[0].run.Font != paintObfFont+"0" || got[0].x != 10 {
		t.Errorf("obfuscated %+v", got[0])
	}
}

// A font lower than 7 pixels cannot be shifted less than what is left of 7: its letters are
// drawn from the line above.
func TestPaintTextTinyFont(t *testing.T) {
	a := &DrawAtlas{paint: &paintPlan{Sizes: []int{4}}}
	es := a.paintEmits(DrawText{X: 0, Y: 18, Text: "a", paint: &paintLine{lib: &uiLib{}, s: 0.5, glyphs: []paintGlyph{{r: 'a', alpha: 255, rgb: 0xFFFFFF}}}}, 0)
	if len(es) != 1 || es[0].row != 1 || es[0].dy != 9 || es[0].sized != paintSizedFont(4) {
		t.Fatalf("%+v", es[0])
	}
}

// The pages' letters have a font of the normal size only: at a larger one the line is the
// client's letters, each after the other by its own width, the spaces kept.
func TestPaintTextPagesLarge(t *testing.T) {
	src := &Source{files: map[string][]byte{"font/glyph_00.png": sheetPNG(map[rune][2]int{'a': {0, 5}, 'b': {0, 5}, 'c': {0, 5}})}}
	lib := &uiLib{packSrc: []*Source{src}}
	_, _, lib.uni = facesOf(nil, []*Source{src})
	// "ab c" at 1.5 times: 4 units a letter and 4 for the space, as the pages measure.
	_, c := paintOps(t, &DrawAtlas{}, lib, `{"o":"t","h":12,"g":[[97,10,18,12,4294967295,4],[98,16,18,12,4294967295,4],[99,28,18,12,4294967295,4]]}`)
	got := drawnGlyphs(c, lib.uni, 0)
	if len(got) != 3 {
		t.Fatalf("drawn %+v", got)
	}
	adv := func(r rune) int { return runeAdvance(r, false, textLarge) }
	if got[0].x != 10 || got[1].x != 10+adv('a') {
		t.Errorf("letters overlap: %+v", got)
	}
	if got[2].x <= got[1].x+adv('b') {
		t.Errorf("the space is gone: %+v", got)
	}
}

// Title letters of a size between the client's three: letters of that height, their far shadow
// painted under them wherever the two lie on the lines; without the font, the nearest size.
func TestPaintTitleSizes(t *testing.T) {
	data, err := os.ReadFile(os.Getenv("DELTA_TEST_TEN"))
	if err != nil {
		t.Skip("no MinecraftTen font file")
	}
	lib := &uiLib{ten: addFace(data, readTen)}
	for y := 18; y < 18+uiRow; y++ {
		op := `{"o":"t","face":"MinecraftTen","h":8.8,"sh":1.7,"g":` + glyphList("STATS", 40, float64(y), 1.6, white, 0) + `}`
		paintOps(t, &DrawAtlas{}, lib, op)
		p := lib.paintPlan()
		if p == nil || !slices.Equal(p.Ten, []int{13}) {
			t.Fatalf("plan %+v", p)
		}
		a := &DrawAtlas{paint: p}
		dl, _ := paintOps(t, a, lib, op)
		all := a.emits(dl, &Compiled{})
		resolveLines(all, 40, uiMaxDY)
		if len(all) != 2 || all[0].color != 0x3F3F3F || all[0].line > all[1].line || all[1].sized != paintTenFont(13) {
			t.Fatalf("at %d: %+v %+v", y, all[0], all[len(all)-1])
		}
	}
}

// The lines of a paragraph in a size the client has not keep their common left edge.
func TestPaintParagraphEdge(t *testing.T) {
	lib := &uiLib{}
	g := glyphList("A long first line of it", 40, 10, 3, white, 0)
	h := glyphList("short", 40, 40, 3, white, 0)
	op := `{"o":"t","h":24,"g":` + g[:len(g)-1] + "," + h[1:] + `}`
	dl, _ := paintOps(t, &DrawAtlas{}, lib, op)
	a := &DrawAtlas{}
	var xs []int
	for i, text := range dl.Texts {
		xs = append(xs, a.paintEmits(text, i)[0].x)
	}
	if len(xs) != 2 || xs[0] != xs[1] {
		t.Errorf("lines start at %v", xs)
	}
}

// A letter height only a server's form has is asked for, and is in the next conversion's plan
// before those its own screens use.
func TestPaintSizeWanted(t *testing.T) {
	op := `{"o":"t","h":6.8,"g":` + glyphList("Pick", 40, 10, 1, white, 0) + `}`
	a := &DrawAtlas{paint: &paintPlan{Sizes: []int{16}}}
	paintOps(t, a, &uiLib{}, op)
	wants := a.PicWants()
	if !slices.Equal(wants, []string{"letters|7"}) {
		t.Fatalf("wants %v", wants)
	}
	lib := &uiLib{}
	lib.painted.used, lib.painted.sizes = true, map[int]int{9: 50, 10: 50, 16: 50, 24: 50}
	lib.paintSizeWants(append(wants, "textures/ui/a|7|7|0"))
	p := lib.paintPlan()
	if !slices.Contains(p.Sizes, 7) || len(p.Sizes) != paintSizesMax {
		t.Fatalf("plan %+v", p)
	}
	b := &DrawAtlas{paint: p}
	paintOps(t, b, lib, op)
	if w := b.PicWants(); len(w) != 0 {
		t.Errorf("asked again: %v", w)
	}
}

// The height asked for is the one drawn with, also where the client's is nearly as near.
func TestPaintWantedSizeUsed(t *testing.T) {
	for _, h := range []string{"5.4", "6.8", "7.2", "8.8", "9.4", "10.6"} {
		op := `{"o":"t","h":` + h + `,"g":` + glyphList("Pick", 40, 10, 1, white, 0) + `}`
		a := &DrawAtlas{paint: &paintPlan{}}
		paintOps(t, a, &uiLib{}, op)
		lib := &uiLib{}
		lib.painted.used = true
		lib.paintSizeWants(a.PicWants())
		b := &DrawAtlas{paint: lib.paintPlan()}
		paintOps(t, b, lib, op)
		if w := b.PicWants(); len(w) != 0 {
			t.Errorf("height %s asked again: %v", h, w)
		}
	}
}
