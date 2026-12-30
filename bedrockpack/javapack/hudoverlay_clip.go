package javapack

import (
	"bytes"
	"image"
	"image/draw"
	"math"
	"strconv"
	"strings"

	"github.com/ezchr/delta/bedrockpack/jsonui"
)

// A picture cut by clip_ratio in its clip_direction: the part clipped away, from the end the
// direction names ("left" and "up" keep the start, "right" and "down" the end, "center" the
// middle), in whole pixels of the picture, as the client cuts it. A ratio that is fixed cuts the
// picture at conversion. One a binding gives is applied when the line is sent: a picture cut from
// a side is a glyph for every column, of which the ones that show are written (they are the
// picture itself, no memory); one cut from the top, the bottom or all round is a glyph for each
// step, in a sheet of them.

const (
	// hudClipColumns is the most columns a bar is cut into.
	hudClipColumns = 128
	// hudClipSteps and hudClipPixels are the most steps, and pixels of a sheet of steps.
	hudClipSteps  = 32
	hudClipPixels = 1 << 18
)

// HudClip is a picture element's clip that follows the server's data.
type HudClip struct {
	Dir string
	// Ratio is the part clipped away until a binding gives another.
	Ratio float64
	// N is the number of columns (left, right), each CellW wide, or of steps.
	N, CellW int
	Adv      []int // the glyphs' advances
	Cols     int   // steps in a row of the sheet
	// Paths are the pictures of a bound texture (Dir hudPathDir, hudoverlay_path.go).
	Paths []string
}

func (c *HudClip) columns() bool { return c.Dir == "left" || c.Dir == "right" }

// pieces are the text that shows the element with ratio of it clipped away, "" nothing; the
// text is 0 wide. In the element's own font (which has the spaces).
func (c *HudClip) pieces(ratio float64) string {
	removed := int(math.Max(0, math.Min(1, ratio))*float64(c.N) + 1e-6)
	if removed >= c.N {
		return ""
	}
	if !c.columns() {
		return hudGlyph(removed) + HudSpace(-c.Adv[removed])
	}
	from, to := 0, c.N-removed
	if c.Dir == "right" {
		from, to = removed, c.N
	}
	var b strings.Builder
	b.WriteString(HudSpace(from * c.CellW))
	for j := from; j < to; j++ {
		b.WriteString(hudGlyph(j))
		b.WriteString(HudSpace(c.CellW - c.Adv[j]))
	}
	b.WriteString(HudSpace(-to * c.CellW))
	return b.String()
}

// hudClipOf is a control's clip: its direction ("" not clipped), the part clipped away and
// whether a binding gives it. A direction with no ratio clips all of the picture, as the client
// does.
func hudClipOf(node, vars map[string]any) (dir string, ratio float64, bound bool) {
	dir, _ = value(node, vars, "clip_direction").(string)
	switch dir {
	case "left", "right", "up", "down", "center":
	default:
		return "", 0, false
	}
	ratio = 1
	switch v := value(node, vars, "clip_ratio").(type) {
	case float64:
		ratio = v
	}
	bound, _ = node["clip_bound"].(bool)
	if s, _ := node["clip_ratio"].(string); strings.HasPrefix(s, "#") {
		bound = true
	}
	return dir, math.Max(0, math.Min(1, ratio)), bound
}

// hudCutSides are the fractions of a w x h picture that ratio takes off its left, top, right and
// bottom, in whole pixels.
func hudCutSides(dir string, ratio float64, w, h int) (l, t, r, b float64) {
	part := func(n int) float64 { return math.Floor(ratio*float64(n)+1e-6) / float64(n) }
	switch dir {
	case "left":
		r = part(w)
	case "right":
		l = part(w)
	case "up":
		b = part(h)
	case "down":
		t = part(h)
	case "center":
		l, t = part(w)/2, part(h)/2
		r, b = l, t
	}
	return
}

// crop is the part r of img, as a picture of its own.
func crop(img *image.NRGBA, r image.Rectangle) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)
	return out
}

// hudUV is the part of src a control's uv and uv_size name; either alone defaults the other
// (from the picture's corner, the whole picture's size).
func hudUV(src *image.NRGBA, uv, size any) *image.NRGBA {
	ux, uy, ok1 := numPair(uv)
	uw, uh, ok2 := numPair(size)
	if !ok2 || uw <= 0 || uh <= 0 {
		uw, uh = float64(src.Bounds().Dx()), float64(src.Bounds().Dy())
	}
	if !ok1 && !ok2 {
		return src
	}
	r := image.Rect(int(ux), int(uy), int(ux+uw), int(uy+uh)).Intersect(src.Bounds())
	if r.Empty() || r == src.Bounds() {
		return src
	}
	return crop(src, r)
}

// grayscale makes img gray (Rec. 601 luma, as uidraw_variant.go's).
func grayscale(img *image.NRGBA) {
	for i := 0; i+3 < len(img.Pix); i += 4 {
		l := uint8(math.Round(0.299*float64(img.Pix[i]) + 0.587*float64(img.Pix[i+1]) + 0.114*float64(img.Pix[i+2])))
		img.Pix[i], img.Pix[i+1], img.Pix[i+2] = l, l, l
	}
}

// clipped adds a picture at x, y, w by h whose clip a binding gives.
func (ui *hudUI) clipped(name, tex string, node map[string]any, src *image.NRGBA, x, y, w, h lin, dir string, ratio float64, layer float64) bool {
	if len(ui.ov.Elems) >= hudMaxElems {
		return false
	}
	c := &HudClip{Dir: dir, Ratio: ratio}
	src = fitGlyph(src)
	var sheet *image.NRGBA
	var cells []image.Rectangle
	var gw, gh int // the pixels the element's box is wide and high
	if c.columns() {
		sw := src.Bounds().Dx()
		c.N = min(sw, hudClipColumns)
		c.CellW = (sw + c.N - 1) / c.N
		gw, gh = c.N*c.CellW, src.Bounds().Dy()
		if gw != sw {
			src = resize(src, gw, gh)
		}
		sheet = src
		for i := range c.N {
			cells = append(cells, image.Rect(i*c.CellW, 0, (i+1)*c.CellW, gh))
		}
	} else {
		if src.Bounds().Dx() > 128 || src.Bounds().Dy() > 128 {
			f := 128 / float64(max(src.Bounds().Dx(), src.Bounds().Dy()))
			src = resize(src, max(1, int(float64(src.Bounds().Dx())*f)), max(1, int(float64(src.Bounds().Dy())*f)))
		}
		gw, gh = src.Bounds().Dx(), src.Bounds().Dy()
		along := gh
		if dir == "center" {
			along = max(gw, gh)
		}
		c.N = max(1, min(along, hudClipSteps, hudClipPixels/(gw*gh)))
		c.Cols = min(c.N, max(1, 1024/gw))
		sheet = image.NewNRGBA(image.Rect(0, 0, c.Cols*gw, (c.N+c.Cols-1)/c.Cols*gh))
		for i := range c.N {
			l, t, r, b := hudCutSides(dir, float64(i)/float64(c.N), gw, gh)
			keep := image.Rect(int(math.Round(l*float64(gw))), int(math.Round(t*float64(gh))),
				gw-int(math.Round(r*float64(gw))), gh-int(math.Round(b*float64(gh))))
			at := image.Pt(i%c.Cols*gw, i/c.Cols*gh)
			draw.Draw(sheet, keep.Add(at), src, keep.Min, draw.Src)
			cells = append(cells, image.Rectangle{Max: image.Pt(gw, gh)}.Add(at))
		}
	}
	for _, r := range cells {
		c.Adv = append(c.Adv, inkWidth(sheet, r)+1)
	}
	var buf bytes.Buffer
	if encodePNG(&buf, sheet) != nil {
		return false
	}
	k := len(ui.ov.Elems)
	file := ui.b.safeName("hudtex", strings.TrimPrefix(strings.ToLower(tex), "textures/"))
	ui.b.files["assets/"+Namespace+"/textures/hud/"+file+".png"] = buf.Bytes()
	alpha := 1.0
	if a, ok := node["alpha"].(float64); ok {
		alpha = a
	}
	ui.add(HudElem{Name: name, Image: true, Font: Namespace + ":hud/e" + strconv.Itoa(k), Tex: "hud/" + file, GlyphH: gh, Clip: c},
		hudLayout{
			x: x, y: y,
			sx:    "(" + w.glsl("ui.x") + "/" + glslFloat(float64(gw)) + ")",
			sy:    "(" + h.glsl("ui.y") + "/" + glslFloat(float64(gh)) + ")",
			alpha: alpha,
		}, layer)
	return true
}

// clipFont writes the font of a clipped picture: a glyph for each column or step, and the
// spaces that put the columns side by side.
func (ui *hudUI) clipFont(k int, e *HudElem, ascent int) {
	c := e.Clip
	cols := c.N
	if !c.columns() {
		cols = c.Cols
	}
	var rows []string
	for i := 0; i < c.N; i += cols {
		row := make([]rune, cols)
		for j := range row {
			if i+j < c.N {
				row[j] = []rune(hudGlyph(i + j))[0]
			}
		}
		rows = append(rows, string(row))
	}
	ui.b.json("assets/"+Namespace+"/font/hud/e"+strconv.Itoa(k)+".json", map[string]any{"providers": []any{
		map[string]any{"type": "space", "advances": hudSpaceAdvances()},
		map[string]any{"type": "bitmap", "file": Namespace + ":" + e.Tex + ".png", "height": e.GlyphH, "ascent": ascent, "chars": rows},
	}})
}

// hudSpaceAdvances are the space font's characters.
func hudSpaceAdvances() map[string]int {
	adv := map[string]int{}
	for bit := 0; bit < hudSpaceBits; bit++ {
		adv[string(HudSpaceRune(bit, false))] = 1 << bit
		adv[string(HudSpaceRune(bit, true))] = -(1 << bit)
	}
	return adv
}

// hudClipValue is the clip ratio a picture has now: the bound one, else its own.
func hudClipValue(c *jsonui.Control) (float64, bool) {
	v, ok := c.Bag["#clip_ratio"]
	if !ok {
		return 0, false
	}
	switch v := v.(type) {
	case float64:
		return v, true
	case bool:
		if v {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}
