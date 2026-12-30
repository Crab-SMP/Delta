package bridge

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/go-mcjava/latest"
	jserver "github.com/ezchr/go-mcjava/server"
	"github.com/ezchr/go-mcjava/text"
	"github.com/ezchr/go-mcjava/wire"
)

// nbtValue reads one NBT payload of the tag (what a dialog of the tests holds).
func nbtValue(t *testing.T, r *wire.Reader, tag byte) any {
	switch tag {
	case text.TagByte:
		return r.Byte()
	case text.TagInt:
		return r.Int32()
	case text.TagString:
		return text.ReadString(r)
	case text.TagList:
		elem, n := r.Byte(), int(r.Int32())
		l := make([]any, 0, n)
		for range n {
			l = append(l, nbtValue(t, r, elem))
		}
		return l
	case text.TagCompound:
		m := map[string]any{}
		for {
			k := r.Byte()
			if k == text.TagEnd || r.Err != nil {
				return m
			}
			name := text.ReadString(r)
			m[name] = nbtValue(t, r, k)
		}
	}
	t.Fatalf("tag %d", tag)
	return nil
}

// dialogOf is the one dialog in out: its width, the body text's parent and its runs with what
// they inherit filled in.
func dialogOf(t *testing.T, out []outPacket) (width int32, parent map[string]any, runs []map[string]any) {
	t.Helper()
	var found []outPacket
	for _, pk := range out {
		if pk.id == latest.ClientboundPlayShowDialog {
			found = append(found, pk)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d dialogs sent", len(found))
	}
	r := wire.NewReader(found[0].w.B)
	if r.VarInt() != 0 || r.Byte() != text.TagCompound {
		t.Fatal("not an inline dialog")
	}
	d := nbtValue(t, r, text.TagCompound).(map[string]any)
	if r.Err != nil || r.Len() != 0 {
		t.Fatalf("dialog does not read: %v, %d bytes left", r.Err, r.Len())
	}
	body := d["body"].([]any)[0].(map[string]any)
	parent = body["contents"].(map[string]any)
	extra, _ := parent["extra"].([]any)
	for _, e := range extra {
		run := map[string]any{}
		for k, v := range parent {
			if k != "extra" && k != "text" {
				run[k] = v
			}
		}
		for k, v := range e.(map[string]any) {
			run[k] = v
		}
		runs = append(runs, run)
	}
	return body["width"].(int32), parent, runs
}

// clickRanges walks a body's text as its space glyphs move and gives, for every click event
// id, the pixels of every line that run it.
func clickRanges(runs []map[string]any) (ranges map[string][][3]int, lines int) {
	ranges, lines = map[string][][3]int{}, 1
	x := 0
	for _, run := range runs {
		var id string
		if ev, ok := run["click_event"].(map[string]any); ok {
			id = ev["id"].(string)
		}
		for _, c := range run["text"].(string) {
			if c == '\n' {
				x, lines = 0, lines+1
				continue
			}
			if run["font"] != javapack.UIFont(0) || c < 0xE000 || c >= 0xE020 {
				continue
			}
			from := x
			if c < 0xE010 {
				x += 1 << (c - 0xE000)
			} else {
				x -= 1 << (c - 0xE010)
			}
			if id == "" {
				continue
			}
			l := ranges[id]
			if k := len(l) - 1; k >= 0 && l[k][0] == lines-1 && l[k][2] == from {
				l[k][2] = x
			} else {
				l = append(l, [3]int{lines - 1, from, x})
			}
			ranges[id] = l
		}
	}
	return ranges, lines
}

// fakeGPU stands in for javapack's GPU menus: an atlas that has them, the click areas of the
// drawn screen's compiler, and glyph runs on the first line of a screen wanted that way.
func fakeGPU(t *testing.T) {
	atlas, layout, compile := gpuAtlas, gpuLayout, gpuCompile
	t.Cleanup(func() { gpuAtlas, gpuLayout, gpuCompile = atlas, layout, compile })
	wanted := false
	gpuAtlas = func(*javapack.DrawAtlas) bool { return true }
	gpuLayout = func(_ *javapack.DrawData, on bool) { wanted = on }
	gpuCompile = func(a *javapack.DrawAtlas, dl *javapack.DrawList) (*javapack.Compiled, bool) {
		if !wanted {
			return a.Compile(dl), false
		}
		c := a.Compile(&javapack.DrawList{W: dl.W, H: dl.H, Hits: dl.Hits})
		glyph := func(s, font string, payload uint32) javapack.DrawRun {
			return javapack.DrawRun{Text: s, Font: font, Color: 0x000FFF, Shadow: true, Shade: payload, Click: -1}
		}
		c.Lines[0] = append(c.Lines[0], glyph("a", "delta:m1", 0xC8012345), glyph("b", "delta:m1", 0xC8012345),
			glyph("c", "delta:m2", 0x48FFFFFF))
		return c, true
	}
}

// gpuPlayer is hudPlayer as a client of the given version.
func gpuPlayer(core string) (*Player, func() []outPacket) {
	p, take := hudPlayer()
	p.jp = &jserver.Player{Info: jserver.ClientInfo{CoreVersion: core}}
	p.log = slog.New(slog.DiscardHandler)
	p.win = newWindows(p)
	return p, take
}

func TestGPUChoice(t *testing.T) {
	for core, want := range map[string]bool{"26.2": true, "26.3": true, "26.4": true, "26.4.1": true, "26.4-rc1": true,
		"26.1": false, "26.1.2": false, "1.21.11": false, "1.21.8": false, "26": false, "": false, "26.5": false, "27.2": false} {
		if got := gpuClient(core); got != want {
			t.Errorf("client %q: %v", core, got)
		}
	}
	fakeGPU(t)
	p, _ := gpuPlayer("26.4")
	atlas := &javapack.DrawAtlas{}
	for value, want := range map[string]bool{"": false, "0": false, "1": true} {
		t.Setenv("DELTA_GPU_MENUS", value)
		if p.useGPUMenu(atlas) != want {
			t.Errorf("DELTA_GPU_MENUS=%q: %v", value, !want)
		}
	}
	// A pack without the menu fonts gets the drawn screen as before.
	gpuAtlas = func(*javapack.DrawAtlas) bool { return false }
	if p.useGPUMenu(atlas) {
		t.Error("a pack without the fonts: a GPU menu")
	}
}

// The packet of a GPU menu: its runs with the marker colour and the payload as a signed
// shadow_color, a body that fits the screen and is as high as the menu, click areas under what
// they belong to, and clicks that reach their hit.
func TestGPUMenuPacket(t *testing.T) {
	t.Setenv("DELTA_GPU_MENUS", "1")
	fakeGPU(t)
	p, take := gpuPlayer("26.2")
	dl := &javapack.DrawList{W: 630, H: 30, Hits: []javapack.DrawHit{
		{X: 10, Y: 0, W: 30, H: 20, Button: 0}, {X: 50, Y: 9, W: 20, H: 9, Button: 1},
		{X: 600, Y: 18, W: 15, H: 9, Button: javapack.HitClose}}}
	atlas := &javapack.DrawAtlas{}
	gpuLayout(&javapack.DrawData{}, p.useGPUMenu(atlas))
	c, gpu := gpuCompile(atlas, dl)
	if !gpu {
		t.Fatal("not a GPU menu")
	}
	size := p.sendDrawn(7, &javapack.DrawData{Title: "T"}, c, gpu)
	out := take()
	width, parent, runs := dialogOf(t, out)
	if width != 648 {
		t.Errorf("width %d", width)
	}
	if parent["shadow_color"] != int32(0) || size == 0 {
		t.Errorf("parent %v, %d bytes", parent["shadow_color"], size)
	}
	var glyphs []string
	for _, r := range runs {
		s := strings.TrimRight(r["text"].(string), "\n")
		if f := r["font"].(string); strings.HasPrefix(f, "delta:m") {
			glyphs = append(glyphs, s+" "+f+" "+r["color"].(string)+" "+strconv.Itoa(int(r["shadow_color"].(int32))))
		} else if r["shadow_color"] != int32(0) {
			t.Errorf("spaces with a shadow: %v", r)
		}
		for _, k := range []string{"bold", "italic", "underlined", "strikethrough", "obfuscated"} {
			if _, ok := r[k]; ok {
				t.Errorf("a plain run names %s", k)
			}
		}
	}
	signed := func(v uint32) string { return strconv.Itoa(int(int32(v))) }
	want := []string{"ab delta:m1 #000fff " + signed(0xC8012345), "c delta:m2 #000fff " + signed(0x48FFFFFF)}
	if !slices.Equal(glyphs, want) || !strings.HasPrefix(signed(0xC8012345), "-") {
		t.Errorf("glyph runs %q, want %q", glyphs, want)
	}
	ranges, lines := clickRanges(runs)
	if lines != 4 {
		t.Errorf("%d lines for 30 pixels", lines)
	}
	wantRanges := map[string][][3]int{
		"delta:fd/7/0": {{0, 10, 40}, {1, 10, 40}, {2, 10, 40}},
		"delta:fd/7/1": {{1, 50, 70}},
		"delta:fd/7/2": {{2, 600, 615}},
	}
	if !reflect.DeepEqual(ranges, wantRanges) {
		t.Errorf("click areas %v, want %v", ranges, wantRanges)
	}
	// A click on the close area, as the client sends its id.
	p.drawnClicked(7, 2)
	if p.drawn.shown || count(take(), latest.ClientboundPlayClearDialog) != 1 {
		t.Error("the close area did not close")
	}
}

// Line breaks go with the runs before them, no run is longer than an NBT string holds, and the
// body fits the screen.
func TestGPULines(t *testing.T) {
	long := strings.Repeat("\U00020000", 20000)
	c := &javapack.Compiled{Width: 10, Lines: [][]javapack.DrawRun{{{Text: long, Font: "f", Click: -1}},
		{{Text: " ", Font: "f", Click: -1}}, {{Text: " ", Font: "f", Click: -1}}}}
	var all []byte
	for _, part := range gpuParts(c) {
		w := &wire.Writer{}
		text.String(w, string(part.text))
		if got := text.ReadString(wire.NewReader(w.B)); got != string(part.text) {
			t.Fatalf("a run of %d bytes is cut to %d", len(part.text), len(got))
		}
		all = append(all, part.text...)
	}
	if want := long + "\n \n "; string(all) != want {
		t.Fatalf("%d bytes of text, want %d", len(all), len(want))
	}
	for width, want := range map[int]int32{300: 325, 630: 648, 700: 709, 1020: 1024} {
		if got := gpuBodyWidth(width); got != want {
			t.Errorf("a screen %d wide: body %d, want %d", width, got, want)
		}
	}
}

// A form of a pack's own screen at both menu sizes: a GPU menu where the client can show one,
// else the drawn screen as before; with GPU menus on neither asks for pictures to be made.
func TestGPUDrawForm(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "textures", "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x * 8), uint8(y * 8), 100, 255})
		}
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, img); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{
		"textures/ui/bg.png": picture.Bytes(),
		"ui/server_form.json": []byte(`{"namespace":"server_form","long_form":{"type":"panel","size":[200,100],
			"controls":[{"bg":{"type":"image","texture":"textures/ui/bg","size":[200,100]}}]}}`),
	} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src, err := javapack.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := javapack.Convert(&javapack.Input{Packs: []*javapack.Source{src}, DrawScreens: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Draw == nil {
		t.Fatal("no drawn screens")
	}
	wants := t.TempDir()
	packCfgMu.Lock()
	oldCfg := packCfgCur
	packCfgCur = &packConfig{dir: wants}
	packCfgMu.Unlock()
	t.Cleanup(func() {
		packCfgMu.Lock()
		packCfgCur = oldCfg
		packCfgMu.Unlock()
	})
	fakeGPU(t)
	draw := func(core, menu string) (gpu bool) {
		t.Helper()
		p, take := gpuPlayer(core)
		p.rem = &Remote{jpack: &javaPack{packBuild: &packBuild{res: res}, menu: menu}}
		// A picture at a size the pack was not made for, as a form would show it.
		res.Draw.Compile(&javapack.DrawList{W: 100, H: 50, Ops: []int{0},
			Images: []javapack.DrawImage{{Tex: "textures/ui/bg", W: 77, H: 33}}})
		if !p.showDrawnForm(1, &bedrockForm{Type: "form", Title: "T"}) {
			t.Fatalf("%s %s: not drawn", core, menu)
		}
		_, _, runs := dialogOf(t, take())
		return slices.ContainsFunc(runs, func(r map[string]any) bool { return r["font"] == "delta:m1" })
	}
	kept := func() int {
		files, _ := filepath.Glob(filepath.Join(wants, "*_wants_*.txt"))
		return len(files)
	}
	t.Setenv("DELTA_GPU_MENUS", "1")
	for _, menu := range []string{javapack.MenuOriginal, javapack.MenuSmall} {
		if !draw("26.3", menu) {
			t.Errorf("%s: a new client did not get a GPU menu", menu)
		}
		if draw("1.21.8", menu) {
			t.Errorf("%s: an old client got a GPU menu", menu)
		}
	}
	if n := kept(); n != 0 {
		t.Errorf("GPU menus on: %d wants files written", n)
	}
	t.Setenv("DELTA_GPU_MENUS", "")
	if draw("26.3", javapack.MenuOriginal) {
		t.Error("GPU menus off: a GPU menu")
	}
	if kept() == 0 {
		t.Error("GPU menus off: nothing wanted (the test no longer asks for a picture)")
	}
}
