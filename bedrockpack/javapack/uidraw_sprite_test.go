package javapack

import (
	"image/color"
	"testing"

	"github.com/ezchr/delta/bedrockpack/jsonui"
)

func spriteBuild(t *testing.T, sidecar string) (*uiBuild, func(props map[string]any) *uiInst) {
	lib := &uiLib{textures: map[string]*uiTexture{"t": {data: testPNG(t, 16, 16), rank: 2}}}
	if sidecar != "" {
		lib.textures["t"].nine, lib.textures["t"].isNine = [4]int{4, 4, 4, 4}, true
	}
	b := &uiBuild{lib: lib, scale: 1}
	return b, func(props map[string]any) *uiInst {
		c := &jsonui.Control{Props: props, Bag: map[string]any{}, Alpha: 1, Visible: true}
		return &uiInst{ctl: c, d: props}
	}
}

// A control's own nineslice_size makes any picture a nine-slice: keep_ratio and fill do not
// apply. One of all zeros leaves the texture's own.
func TestControlNineSlice(t *testing.T) {
	b, mk := spriteBuild(t, "")
	n := mk(map[string]any{"nineslice_size": 4.0, "fill": true})
	if _, _, w, h := keepRatio(b, n, "t", 0, 0, 200, 30); w != 200 || h != 30 {
		t.Errorf("kept the ratio: %v x %v", w, h)
	}
	if tex, _, _, w, _, _ := b.spriteVariant(n, "t", 0, 0, 200, 30); tex != "t#n4,4,4,4" || w != 200 {
		t.Errorf("fill on a nine-slice: %s %v", tex, w)
	}
	b, mk = spriteBuild(t, "nine")
	if tex, _, _, _, _, _ := b.spriteVariant(mk(map[string]any{"nineslice_size": 0.0}), "t", 0, 0, 20, 20); tex != "t" {
		t.Errorf("a zero nineslice_size: %s", tex)
	}
}

// A clipped nine-slice keeps its border on the side kept, cuts the middle by the ratio of the
// middle, and draws no far border.
func TestNineSliceClipRatio(t *testing.T) {
	b, mk := spriteBuild(t, "nine")
	// 100 wide, borders 4: the middle is 92 and half of it goes.
	for _, c := range []struct {
		dir, tex string
		x, w     float64
	}{{"left", "t#c0,0,8,16#n4,4,0,4", 0, 50}, {"right", "t#c8,0,16,16#n0,4,4,4", 50, 50}} {
		tex, x, _, w, _, ok := b.spriteVariant(mk(map[string]any{"clip_direction": c.dir, "clip_ratio": 0.5}), "t", 0, 0, 100, 20)
		if !ok || tex != c.tex || x != c.x || w != c.w {
			t.Errorf("%s: %s %v %v", c.dir, tex, x, w)
		}
	}
	if _, _, _, _, _, ok := b.spriteVariant(mk(map[string]any{"clip_direction": "left", "clip_ratio": 1.0}), "t", 0, 0, 100, 20); ok {
		t.Error("all cut away and drawn")
	}
}

// A negative uv_size mirrors the part, a base_size is the control's to give, the fourth part of
// color fades the picture.
func TestSpriteMirrorBaseAlpha(t *testing.T) {
	b, mk := spriteBuild(t, "")
	if tex, _, _, _, _, _ := b.spriteVariant(mk(map[string]any{"uv": []any{8.0, 0.0}, "uv_size": []any{-8.0, 16.0}}), "t", 0, 0, 16, 16); tex != "t#c0,0,8,16#m1" {
		t.Errorf("mirrored: %s", tex)
	}
	if tex, _, _, _, _, _ := b.spriteVariant(mk(map[string]any{"color": []any{1.0, 1.0, 1.0, 0.5}}), "t", 0, 0, 16, 16); tex != "t#a50" {
		t.Errorf("faded by colour: %s", tex)
	}
	b, mk = spriteBuild(t, "nine")
	if tex, _, _, _, _, _ := b.spriteVariant(mk(map[string]any{"base_size": []any{8.0, 8.0}}), "t", 0, 0, 40, 40); tex != "t#b8,8" {
		t.Errorf("base_size: %s", tex)
	}
	// The variant is at base_size: borders of 8 texels drawn 4 wide.
	v := b.lib.makeVariant("t#b8,8#n2,2,2,2")
	if v == nil || v.decode().Bounds().Dx() != 8 {
		t.Fatalf("%+v", v)
	}
}

// Colours given as one number, and a line thinner than a unit.
func TestGreyAndHairline(t *testing.T) {
	ui := `{"namespace":"server_form","custom_form":{"type":"panel","size":[100,50],"controls":[
	 {"back":{"type":"image","texture":"textures/page","size":[100,50],"keep_ratio":false,"color":0.5}},
	 {"line":{"type":"image","texture":"textures/page","size":[100,0.4],"keep_ratio":false}}]}}`
	lib := loadUILib([]*Source{{files: map[string][]byte{"ui/server_form.json": []byte(ui),
		"textures/page.png": solidPNG(4, 4, color.NRGBA{255, 255, 255, 255})}}})
	dl, ok := lib.layoutAt(&DrawData{Custom: []FormElementIn{}}, 1)
	if !ok || len(dl.Images) != 2 || dl.Images[0].Tint != 0x808080 || dl.Images[1].H != 1 {
		t.Fatalf("%v %+v", ok, dl.Images)
	}
}
