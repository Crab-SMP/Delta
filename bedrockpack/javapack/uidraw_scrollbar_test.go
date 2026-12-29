package javapack

import (
	"image/color"
	"testing"
)

// A scrolling panel's bar is drawn while there is more than the view shows, its box as far down
// as the content is scrolled.
func TestScrollBarDrawn(t *testing.T) {
	ui := func(content string) []byte {
		return []byte(`{"namespace":"server_form","custom_form":{"type":"panel","size":[100,50],"controls":[
		 {"sv":{"type":"scroll_view","size":[100,50],"scroll_view_port":"port","scroll_content":"content",
		  "scrollbar_track":"track","scrollbar_box":"box","controls":[
		  {"port":{"type":"panel","size":[90,50],"anchor_from":"top_left","anchor_to":"top_left","controls":[
		   {"content":{"type":"image","texture":"textures/page","size":[90,` + content + `],"keep_ratio":false,"anchor_from":"top_left","anchor_to":"top_left"}}]}},
		  {"track":{"type":"scroll_track","size":[4,50],"anchor_from":"top_right","anchor_to":"top_right","controls":[
		   {"box":{"type":"scrollbar_box","size":[4,10],"anchor_from":"top_left","anchor_to":"top_left","controls":[
		    {"knob":{"type":"image","texture":"textures/knob","size":[4,10],"keep_ratio":false}}]}}]}}]}}]}}`)
	}
	lay := func(content string, scroll map[string]int) *DrawList {
		png := solidPNG(4, 4, color.NRGBA{255, 255, 255, 255})
		lib := loadUILib([]*Source{{files: map[string][]byte{"ui/server_form.json": ui(content), "textures/page.png": png, "textures/knob.png": png}}})
		dl, ok := lib.layoutAt(&DrawData{Custom: []FormElementIn{}, Toggles: map[string]bool{}, Scroll: scroll}, 1)
		if !ok {
			t.Fatalf("not drawn: %v", dl.Missing)
		}
		return dl
	}
	knob := func(dl *DrawList) (int, bool) {
		for _, im := range dl.Images {
			if im.Tex == "textures/knob" {
				return im.Y, true
			}
		}
		return 0, false
	}
	top := lay("150", map[string]int{})
	y0, ok := knob(top)
	if !ok {
		t.Fatalf("no box: %+v", top.Images)
	}
	var key string
	for _, h := range top.Hits {
		if h.Button == HitScroll && h.Arg > 0 {
			key = h.Key
		}
	}
	if key == "" {
		t.Fatal("no arrow")
	}
	// Half of the 100 to scroll: the box, sized to the third shown (17), is half way down.
	if y, _ := knob(lay("150", map[string]int{key: 50})); y < y0+16 || y > y0+17 {
		t.Errorf("box at %d, at the top %d", y, y0)
	}
	if _, ok := knob(lay("40", map[string]int{})); ok {
		t.Error("a box with nothing to scroll")
	}
}
