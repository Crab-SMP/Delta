package javapack

import (
	"bytes"
	"crypto/sha1"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"path"
	"strings"
)

// Chest icons: the pictures of server menus as item models, for menus shown as a chest. Every
// texture a form button could name gets a flat item model (Result.ChestIcons).

const maxChestIcon = 64

var chestIconSkip = []string{"textures/cosmetics/", "textures/font/", "textures/gui/", "textures/environment/"}

func (b *builder) chestIcon(key string, data []byte, tga bool) {
	for _, d := range chestIconSkip {
		if strings.HasPrefix(key, d) {
			return
		}
	}
	raw, size, err := toPNG(data, tga)
	if err != nil || size.X < 1 || size.Y < 1 || size.X > maxIconSource || size.Y > maxIconSource {
		return
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return
	}
	b.chestPicture(key, src)
}

// chestPhotos makes the icons of a pack's JPEG pictures, which the icon font has none of.
func (b *builder) chestPhotos(s *Source) {
	for _, n := range s.Files("textures/ui/") {
		if ext := path.Ext(n); ext != ".jpg" && ext != ".jpeg" {
			continue
		}
		f, _ := s.File(n)
		if img, err := jpeg.Decode(bytes.NewReader(f)); err == nil && img.Bounds().Dx() <= maxIconSource && img.Bounds().Dy() <= maxIconSource {
			b.chestPicture(iconKey(n), img)
		}
	}
}

// chestPicture makes a picture's icon: the first frame of a strip, the middle of a photo, all of any other.
func (b *builder) chestPicture(key string, src image.Image) {
	r := src.Bounds()
	size := r.Size()
	if w, h := r.Dx(), r.Dy(); w >= 3*h && w%h == 0 {
		r.Max.X = r.Min.X + h
	} else if _, photo := src.(*image.YCbCr); !photo && (5*w >= 8*h || 5*h >= 8*w) {
		return // a banner or a full figure: a sliver in a slot, so the menu's item is used instead
	} else if photo && w > h {
		r.Min.X += (w - h) / 2
		r.Max.X = r.Min.X + h
	}
	if (strings.HasPrefix(key, "textures/blocks/") || strings.HasPrefix(key, "textures/items/")) && isStrip(size) {
		r.Max.Y = r.Min.Y + size.X
	}
	side := max(r.Dx(), r.Dy())
	square := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.Draw(square, image.Rect(0, 0, r.Dx(), r.Dy()).Add(image.Pt((side-r.Dx())/2, (side-r.Dy())/2)), src, r.Min, draw.Src)
	out := square
	if side > maxChestIcon {
		out = shrinkSquare(square, maxChestIcon)
	}
	var buf bytes.Buffer
	if encodePNG(&buf, out) != nil {
		return
	}
	if b.res.ChestIcons == nil {
		b.res.ChestIcons = map[string]string{}
	}
	sum := sha1.Sum(buf.Bytes())
	if b.chestSame == nil {
		b.chestSame = map[string]string{}
	}
	if id, ok := b.chestSame[string(sum[:])]; ok {
		b.res.ChestIcons[key] = id
		return
	}
	safe := b.safeName("ci", strings.TrimPrefix(key, "textures/"))
	b.files["assets/"+Namespace+"/textures/item/ci/"+safe+".png"] = buf.Bytes()
	b.json("assets/"+Namespace+"/models/ci/"+safe+".json", map[string]any{"parent": "minecraft:item/generated",
		"textures": map[string]string{"layer0": Namespace + ":item/ci/" + safe}})
	b.json("assets/"+Namespace+"/items/ci/"+safe+".json", map[string]any{"model": map[string]any{
		"type": "minecraft:model", "model": Namespace + ":ci/" + safe}})
	id := Namespace + ":ci/" + safe
	b.chestSame[string(sum[:])] = id
	b.res.ChestIcons[key] = id
}

// shrinkSquare averages a square picture down to n pixels, weighted by alpha.
func shrinkSquare(src *image.NRGBA, n int) *image.NRGBA {
	side := src.Rect.Dx()
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		y0, y1 := y*side/n, max((y+1)*side/n, y*side/n+1)
		for x := range n {
			x0, x1 := x*side/n, max((x+1)*side/n, x*side/n+1)
			var sr, sg, sb, sa, count int
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					c := src.NRGBAAt(xx, yy)
					a := int(c.A)
					sr, sg, sb, sa, count = sr+int(c.R)*a, sg+int(c.G)*a, sb+int(c.B)*a, sa+a, count+1
				}
			}
			if sa == 0 {
				continue
			}
			i := out.PixOffset(x, y)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(sr/sa), uint8(sg/sa), uint8(sb/sa), uint8(sa/count)
		}
	}
	return out
}

// GameItemOf is the Java item a texture path of the game itself shows ("textures/items/diamond" ->
// "diamond"), "" when there is none.
func GameItemOf(texture string) string {
	key := iconKey(texture)
	kind, rel := "", ""
	if r, ok := strings.CutPrefix(key, "textures/items/"); ok {
		kind, rel = "item", r
	} else if r, ok := strings.CutPrefix(key, "textures/blocks/"); ok {
		kind, rel = "block", r
	} else {
		return ""
	}
	file, ok := javaTextureFor(kind, rel)
	if !ok {
		return ""
	}
	_, name, _ := strings.Cut(file, "/")
	return name
}

// ChestIcon is the item model of a texture of the packs.
func (r *Result) ChestIcon(texture string) (string, bool) {
	if r == nil {
		return "", false
	}
	id, ok := r.ChestIcons[iconKey(texture)]
	return id, ok
}
