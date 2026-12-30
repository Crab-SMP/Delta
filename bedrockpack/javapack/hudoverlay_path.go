package javapack

import (
	"bytes"
	"image"
	"image/draw"
	"math"
	"slices"
	"strconv"
	"strings"
)

// A picture whose texture a binding gives ('textures/ui/x/' + a part of the title): the element
// has a glyph for every picture of the pack the path can name, and the line sent has the one of
// the path the HUD shows now.

const (
	// hudPathPictures is the most pictures a bound texture picks from, and hudPathSide the most
	// pixels a side of their glyphs (they are all in the client's memory).
	hudPathPictures = 64
	hudPathSide     = 48
)

// hudPathDir is the Dir of a HudClip whose glyphs are pictures by their paths.
const hudPathDir = "path"

// pathPictures are the packs' pictures whose path starts with prefix, sorted; nil when there
// are none or too many.
func (ui *hudUI) pathPictures(prefix string) []string {
	prefix = strings.ToLower(trimPicExt(prefix))
	if !strings.HasPrefix(prefix, "textures/") || len(prefix) <= len("textures/ui/") {
		return nil
	}
	var out []string
	for k := range ui.b.lib().textures {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		if _, _, ok := ui.b.packPicture(k); ok {
			out = append(out, k)
		}
	}
	if len(out) > hudPathPictures {
		return nil
	}
	slices.Sort(out)
	return out
}

// switched adds a picture at x, y, w by h that shows whichever of paths the HUD names.
func (ui *hudUI) switched(name string, paths []string, node map[string]any, px, py, w, h lin, to [2]float64, auto bool, layer float64) bool {
	if len(ui.ov.Elems) >= hudMaxElems {
		return false
	}
	var pics []*image.NRGBA
	var kept []string
	for _, p := range paths {
		if src, _ := ui.picture(p); src != nil {
			pics, kept = append(pics, hudUV(src, node["uv"], node["uv_size"])), append(kept, p)
		}
	}
	if len(pics) == 0 {
		return false
	}
	if auto {
		w, h = lin{0, float64(pics[0].Bounds().Dx())}, lin{0, float64(pics[0].Bounds().Dy())}
	}
	bw, bh := w.A*hudLayoutW1+w.B, h.A*hudLayoutH1+h.B
	if bw <= 0 || bh <= 0 {
		return false
	}
	// No finer than the pictures are, nor than the glyphs' limit.
	finest := 0.0
	for _, src := range pics {
		finest = math.Max(finest, math.Min(float64(src.Bounds().Dx())/bw, float64(src.Bounds().Dy())/bh))
	}
	f := min(hudDetail, finest, hudPathSide/math.Max(bw, bh))
	gw, gh := max(1, int(math.Round(bw*f))), max(1, int(math.Round(bh*f)))
	c := &HudClip{Dir: hudPathDir, N: len(pics), Paths: kept, Cols: min(len(pics), max(1, 1024/gw))}
	sheet := image.NewNRGBA(image.Rect(0, 0, c.Cols*gw, (c.N+c.Cols-1)/c.Cols*gh))
	for i, src := range pics {
		// Each keeps its shape in the box, as the client draws it.
		cw, ch := gw, gh
		if node["keep_ratio"] != false && node["fill"] != true {
			sw, sh := float64(src.Bounds().Dx()), float64(src.Bounds().Dy())
			s := math.Min(float64(gw)/sw, float64(gh)/sh)
			cw, ch = max(1, int(math.Round(sw*s))), max(1, int(math.Round(sh*s)))
		}
		cell := image.Rect(0, 0, gw, gh).Add(image.Pt(i%c.Cols*gw, i/c.Cols*gh))
		at := cell.Min.Add(image.Pt((gw-cw)/2, (gh-ch)/2))
		draw.Draw(sheet, image.Rect(0, 0, cw, ch).Add(at), resize(src, cw, ch), image.Point{}, draw.Src)
		c.Adv = append(c.Adv, inkWidth(sheet, cell)+1)
	}
	var buf bytes.Buffer
	if encodePNG(&buf, sheet) != nil {
		return false
	}
	k := len(ui.ov.Elems)
	file := ui.b.safeName("hudtex", "bound/"+name)
	ui.b.files["assets/"+Namespace+"/textures/hud/"+file+".png"] = buf.Bytes()
	alpha := 1.0
	if a, ok := node["alpha"].(float64); ok {
		alpha = a
	}
	ui.add(HudElem{Name: name, Image: true, Font: Namespace + ":hud/e" + strconv.Itoa(k), Tex: "hud/" + file, GlyphH: gh, Clip: c},
		hudLayout{
			x: px.add(w.mul(-to[0])), y: py.add(h.mul(-to[1])),
			sx:    "(" + w.glsl("ui.x") + "/" + glslFloat(float64(gw)) + ")",
			sy:    "(" + h.glsl("ui.y") + "/" + glslFloat(float64(gh)) + ")",
			alpha: alpha,
		}, layer)
	return true
}

// path is the text that shows the picture of path tex, "" none; 0 wide.
func (c *HudClip) path(tex string) string {
	i, ok := slices.BinarySearch(c.Paths, strings.ToLower(trimPicExt(tex)))
	if !ok {
		return ""
	}
	return hudGlyph(i) + HudSpace(-c.Adv[i])
}
