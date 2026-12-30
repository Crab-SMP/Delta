package javapack

import (
	"encoding/json"
	"image/color"
	"strings"
	"testing"
)

// fakeHelper answers every layout with frame, as a helper with these features would, and gives
// the requests it got.
func fakeHelper(t *testing.T, frame string, features ...string) *[]map[string]any {
	t.Helper()
	old := perlinAsk
	t.Cleanup(func() { perlinAsk = old })
	var got []map[string]any
	perlinAsk = func(_ *uiLib, request func(map[string]bool) map[string]any) (*perlinFrame, bool) {
		has := map[string]bool{}
		for _, f := range features {
			has[f] = true
		}
		got = append(got, request(has))
		var fr perlinFrame
		if err := json.Unmarshal([]byte(frame), &fr); err != nil {
			t.Fatal(err)
		}
		return &fr, true
	}
	return &got
}

// helperControls is a made frame: a control per line as "parent|id|type|x,y,w,h|extra JSON", the
// first the screen, under it the form factory and its form.
func helperControls(lines ...string) string {
	all := append([]string{"-1|screen|screen|0,0,640,360|", "0|server_form_factory|factory|0,0,640,360|", "1|form|panel|100,100,200,100|"}, lines...)
	var out []string
	paths := make([]string, len(all))
	for i, l := range all {
		f := strings.SplitN(l, "|", 5)
		p := 0
		for _, c := range f[0] {
			if c != '-' {
				p = p*10 + int(c-'0')
			}
		}
		switch {
		case i == 0:
			paths[i] = "/screen"
		case i == 2:
			paths[i] = paths[1] + "/factory:server_form_factory:long_form"
		default:
			paths[i] = paths[p] + "/" + f[1]
		}
		c := `{"p":` + f[0] + `,"id":"` + f[1] + `","type":"` + f[2] + `","path":"` + paths[i] + `","index":-1,"rect":[` + f[3] +
			`],"clip":[0,0,640,360],"alpha":1,"enabled":true`
		if f[4] != "" {
			c += "," + f[4]
		}
		out = append(out, c+"}")
	}
	return `{"ok":true,"controls":[` + strings.Join(out, ",") + `]}`
}

func statePack(names ...string) *uiLib {
	files := map[string][]byte{"ui/server_form.json": []byte(`{"namespace":"server_form","long_form":{"type":"panel","size":[200,100]}}`)}
	for i, n := range names {
		files["textures/"+n+".png"] = solidPNG(4, 4, color.NRGBA{uint8(i * 30), 255, 255, 255})
	}
	return loadUILib([]*Source{{files: files}})
}

func imageAt(dl *DrawList, tex string) *DrawImage {
	for i := range dl.Images {
		if dl.Images[i].Tex == tex && dl.Images[i].W > 0 {
			return &dl.Images[i]
		}
	}
	return nil
}

// A helper that names "state" gets the player's toggles and scroll offsets and lays the screen
// out with them: what it lists is drawn as it is, and only the cut and the arrows are Go's.
func TestHelperState(t *testing.T) {
	frame := helperControls(
		"2|back|image|100,100,200,100|\"props\":{\"texture\":\"textures/page\",\"keep_ratio\":false}",
		"2|tab|toggle|100,100,20,10|\"props\":{\"toggle_name\":\"tabs\",\"toggle_group_forced_index\":1,\"checked_control\":\"on\",\"unchecked_control\":\"off\"}",
		// The helper's own state shows "on" though the look Go would pick is not here.
		"4|on|image|100,100,20,10|\"props\":{\"texture\":\"textures/on\"}",
		"2|sv|scroll_view|100,120,200,50|\"scroll\":[40,100],\"props\":{\"scroll_view_port\":\"port\",\"scroll_content\":\"content\"}",
		"6|port|panel|100,120,190,50|",
		"7|content|panel|100,80,190,150|",
		"8|row|image|100,130,190,10|\"props\":{\"texture\":\"textures/row\",\"keep_ratio\":false}",
	)
	got := fakeHelper(t, frame, "state")
	lib := statePack("page", "on", "off", "row")
	sv := "/screen/server_form_factory/factory:server_form_factory:long_form/sv"
	d := &DrawData{Title: "t", Toggles: map[string]bool{"tabs#1": false}, Scroll: map[string]int{sv: 40}}
	dl, ok := lib.layoutAt(d, 1)
	if !ok {
		t.Fatalf("not drawn: %v", dl.Missing)
	}
	req := (*got)[0]
	if tg, _ := req["toggles"].(map[string]bool); len(tg) != 1 || tg["tabs#1"] {
		t.Errorf("toggles sent: %v", req["toggles"])
	}
	if sc, _ := req["scroll"].(map[string]float64); sc[sv] != 40 {
		t.Errorf("scroll sent: %v", req["scroll"])
	}
	if imageAt(dl, "textures/on") == nil {
		t.Error("the look the helper lists is left out")
	}
	row := imageAt(dl, "textures/row")
	if row == nil || row.Y+dl.Y0 != 130 {
		t.Errorf("row moved again: %+v", row)
	}
	arrows := map[int]string{}
	for _, h := range dl.Hits {
		if h.Button == HitScroll {
			arrows[h.Arg] = h.Key
		}
	}
	if arrows[1] != sv || arrows[-1] != sv {
		t.Errorf("arrows: %v", arrows)
	}

	// At small text the layout is at 3/4 of its units, so an offset in pixels is more of them.
	lib = statePack("page", "on", "off", "row")
	d.Scroll[sv] = 45
	lib.layoutAt(d, 0.8)
	if sc, _ := (*got)[len(*got)-1]["scroll"].(map[string]float64); sc[sv] != 60 {
		t.Errorf("scroll sent at k 0.75: %v", sc)
	}

	// A helper without the feature is asked as before.
	got = fakeHelper(t, frame)
	lib.layoutAt(d, 1)
	if req := (*got)[0]; req["toggles"] != nil || req["scroll"] != nil {
		t.Errorf("state sent to a helper that does not take it: %v", req)
	}
}

// A disabled toggle shows its locked look; the helper lists only that one.
func TestDisabledToggleDrawn(t *testing.T) {
	frame := helperControls(
		"2|back|image|100,100,200,100|\"props\":{\"texture\":\"textures/page\",\"keep_ratio\":false}",
		"2|tab|toggle|100,100,20,10|\"bag\":{\"#enabled\":false},\"props\":{\"toggle_name\":\"t\",\"checked_control\":\"on\",\"unchecked_control\":\"off\",\"unchecked_locked_control\":\"locked\"}",
		"4|locked|image|100,100,20,10|\"props\":{\"texture\":\"textures/locked\"}",
	)
	fakeHelper(t, frame)
	dl, ok := statePack("page", "locked").layoutAt(&DrawData{Title: "t"}, 1)
	if !ok || imageAt(dl, "textures/locked") == nil {
		t.Fatalf("locked look not drawn: %v %+v", ok, dl.Images)
	}
}

// The same in the Go engine, which has every look: the locked one, not the unchecked one.
func TestDisabledToggleGoEngine(t *testing.T) {
	look := func(name, tex string) string {
		return `{"` + name + `":{"type":"image","texture":"textures/` + tex + `","size":[20,10]}}`
	}
	ui := `{"namespace":"server_form","custom_form":{"type":"panel","size":[100,50],"controls":[
	 {"back":{"type":"image","texture":"textures/page","size":[100,50],"keep_ratio":false}},
	 {"t":{"type":"toggle","enabled":false,"toggle_name":"t","size":[20,10],"checked_control":"on","unchecked_control":"off",
	  "unchecked_locked_control":"locked","controls":[` + look("on", "on") + "," + look("off", "off") + "," + look("locked", "locked") + `]}}]}}`
	png := solidPNG(4, 4, color.NRGBA{255, 255, 255, 255})
	lib := loadUILib([]*Source{{files: map[string][]byte{"ui/server_form.json": []byte(ui), "textures/page.png": png,
		"textures/on.png": png, "textures/off.png": png, "textures/locked.png": png}}})
	dl, ok := lib.layoutAt(&DrawData{Custom: []FormElementIn{}}, 1)
	if !ok || imageAt(dl, "textures/locked") == nil || imageAt(dl, "textures/off") != nil || imageAt(dl, "textures/on") != nil {
		t.Fatalf("looks drawn: %v %+v", ok, dl.Images)
	}
}
