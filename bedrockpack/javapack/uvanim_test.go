package javapack

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// A strip of frames picked by life_time becomes a Java animated texture of those frames.
func TestUVAnimFrames(t *testing.T) {
	strip := image.NewNRGBA(image.Rect(0, 0, 4, 16)) // four frames of 4x4
	for y := range 16 {
		for x := range 4 {
			strip.SetNRGBA(x, y, color.NRGBA{uint8(y / 4 * 60), 0, 0, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, strip)
	b := &builder{files: map[string][]byte{"assets/" + Namespace + "/textures/item/s.png": buf.Bytes()}}
	rc := `{"uv_anim": {"offset": [0.0, "math.min(math.mod(math.floor(query.life_time * 20), 8), 3) / 4"], "scale": [1.0, "1 / 4"]}, "ignore_lighting": true}`
	b.rcs = map[string]json.RawMessage{"controller.render.t": json.RawMessage(rc)}
	look := b.uvLookOf(&entityDef{renderControllers: []json.RawMessage{json.RawMessage(`"controller.render.t"`)}})
	if !look.fullBright {
		t.Fatal("not full bright")
	}
	got := b.uvTexture(texInfo{id: Namespace + ":item/s", size: image.Pt(4, 16)}, look)
	if got.size != image.Pt(4, 4) || got.id == Namespace+":item/s" {
		t.Fatalf("texture %+v", got)
	}
	file := "assets/" + Namespace + "/textures/" + got.id[len(Namespace)+1:] + ".png"
	img, err := png.Decode(bytes.NewReader(b.files[file]))
	if err != nil || img.Bounds().Dx() != 4 || img.Bounds().Dy() != 16 {
		t.Fatalf("strip %v %v", img.Bounds(), err)
	}
	var meta struct {
		Animation struct {
			Width, Height int
			Frames        []struct{ Index, Time int }
		}
	}
	if err := json.Unmarshal(b.files[file+".mcmeta"], &meta); err != nil {
		t.Fatal(err)
	}
	// Frames 0, 1, 2 for a tick each, then 3 held for the other five of the eight.
	f := meta.Animation.Frames
	if meta.Animation.Width != 4 || meta.Animation.Height != 4 || len(f) != 4 || f[3].Index != 3 || f[3].Time != 5 {
		t.Fatalf("animation %s", b.files[file+".mcmeta"])
	}
}
