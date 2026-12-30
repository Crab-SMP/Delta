package bridge

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/go-mcjava/text"
	"github.com/ezchr/go-mcjava/wire"
)

// GPU menus: a drawn screen compiled to one line of glyphs without height, which the pack's text
// shader moves to their places and stretches (javapack), so it needs no picture made for the
// size a form shows it at. Its click areas are the spaces of every line, as ever. The dialog is
// the drawn screen's (forms_drawn.go) with a shorter body text.
//
// DELTA_GPU_MENUS=1 turns them on until they are proven; then they become the default and =0
// turns them off. A client that cannot show them gets the drawn screen as before.

// What javapack has of GPU menus. STAND-INS until it has them: no atlas can.
var (
	// gpuAtlas reports whether the pack has the menu fonts (DrawAtlas.GPU).
	gpuAtlas = func(atlas *javapack.DrawAtlas) bool { return false }
	// gpuLayout says before LayoutForm which kind of screen is wanted (DrawData.GPU).
	gpuLayout = func(data *javapack.DrawData, on bool) {}
	// gpuCompile compiles the screen; gpu: its lines are a GPU menu's (Compiled.GPU). A screen
	// without a paint list (an NPC dialogue, no layout helper) comes back as before.
	gpuCompile = func(atlas *javapack.DrawAtlas, dl *javapack.DrawList) (c *javapack.Compiled, gpu bool) {
		return atlas.Compile(dl), false
	}
)

// gpuMenusOn is the DELTA_GPU_MENUS switch (javapack.GPUMenus).
func gpuMenusOn() bool { return os.Getenv("DELTA_GPU_MENUS") == "1" }

// useGPUMenu reports whether the player's drawn screens of this pack are to be GPU menus: the
// one place that says.
func (p *Player) useGPUMenu(atlas *javapack.DrawAtlas) bool {
	return gpuMenusOn() && gpuAtlas(atlas) && p.jp != nil && gpuClient(p.jp.Info.CoreVersion)
}

// gpuClient reports whether a client has a text shader the pack's GPU menus replace. core is
// the version of its own minecraft:core pack, which says the client's version also behind a
// proxy that translates an older one's packets; "" (it named none) is not known to work.
func gpuClient(core string) bool {
	major, rest, _ := strings.Cut(core, ".")
	digits := 0
	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	minor, _ := strconv.Atoi(rest[:digits])
	return major == "26" && minor >= 2 && minor <= 4
}

// gpuFit is the widest body text that still is on a 640 wide screen (8 of it is padding); a
// wider one is moved off its middle.
const gpuFit = 648

// gpuBodyWidth is the body text's width for a GPU screen width pixels wide. Its line is width+1
// long and must not wrap; the room beyond that is given only as far as the screen goes.
func gpuBodyWidth(width int) int32 {
	return int32(min(1024, max(width+9, min(width+9+drawnSlack, gpuFit))))
}

// gpuTextCap bounds one run's text: an NBT string holds 65535 bytes of modified UTF-8, which
// takes 6 bytes for a character UTF-8 writes in 4.
const gpuTextCap = 16000

// gpuStyle is what a run of a GPU body says of its text.
type gpuStyle struct {
	font               string
	color, shadow      uint32
	bold, italic, obfu bool
	click              int
}

type gpuPart struct {
	st   gpuStyle
	text []byte
}

// gpuParts joins the lines' runs into as few as the styles allow, across lines too (a line break
// shows nothing, so it goes with the run before it).
func gpuParts(c *javapack.Compiled) []gpuPart {
	var parts []gpuPart
	add := func(st gpuStyle, s string) {
		for s != "" {
			n := len(s)
			if n > gpuTextCap {
				for n = gpuTextCap; !utf8.RuneStart(s[n]); n-- {
				}
			}
			if k := len(parts) - 1; k >= 0 && parts[k].st == st && len(parts[k].text)+n <= gpuTextCap {
				parts[k].text = append(parts[k].text, s[:n]...)
			} else {
				parts = append(parts, gpuPart{st, []byte(s[:n])})
			}
			s = s[n:]
		}
	}
	for i, l := range c.Lines {
		if i > 0 {
			if k := len(parts) - 1; k >= 0 && len(parts[k].text) < gpuTextCap {
				parts[k].text = append(parts[k].text, '\n')
			} else {
				add(gpuStyle{font: javapack.UIFont(0), color: 0xFFFFFF, click: -1}, "\n")
			}
		}
		for _, r := range l {
			add(gpuStyle{r.Font, r.Color, r.ShadowARGB(), r.Bold, r.Italic, r.Obfuscated, r.Click}, r.Text)
		}
	}
	return parts
}

// writeGPULines writes a GPU screen's body text. The runs inherit from the parent the font and
// colour most glyph runs have (those with a shadow_color, the payload), and no shadow (a text
// that names none gets the client's own); a run names only what differs.
func writeGPULines(w *wire.Writer, c *javapack.Compiled, form uint32) {
	parts := gpuParts(c)
	fonts, colors := map[string]int{}, map[uint32]int{}
	var font string
	var color uint32
	glyphs := slices.ContainsFunc(parts, func(p gpuPart) bool { return p.st.shadow != 0 })
	for _, p := range parts {
		if glyphs && p.st.shadow == 0 {
			continue
		}
		if fonts[p.st.font]++; fonts[p.st.font] > fonts[font] {
			font = p.st.font
		}
		if colors[p.st.color]++; colors[p.st.color] > colors[color] {
			color = p.st.color
		}
	}
	text.StringTag(w, "text", "")
	if len(parts) == 0 {
		w.Byte(text.TagEnd)
		return
	}
	text.StringTag(w, "font", font)
	text.StringTag(w, "color", "#"+hex6(color))
	text.IntTag(w, "shadow_color", 0)
	text.ListStart(w, "extra", text.TagCompound, len(parts))
	prefix := drawAction + strconv.FormatUint(uint64(form), 10) + "/"
	for _, p := range parts {
		st := p.st
		text.StringTag(w, "text", string(p.text))
		if st.font != font {
			text.StringTag(w, "font", st.font)
		}
		if st.color != color {
			text.StringTag(w, "color", "#"+hex6(st.color))
		}
		if st.shadow != 0 {
			text.IntTag(w, "shadow_color", int32(st.shadow))
		}
		if st.bold {
			text.ByteTag(w, "bold", 1)
		}
		if st.italic {
			text.ByteTag(w, "italic", 1)
		}
		if st.obfu {
			text.ByteTag(w, "obfuscated", 1)
		}
		if st.click >= 0 {
			text.Key(w, text.TagCompound, "click_event")
			text.StringTag(w, "action", "custom")
			text.StringTag(w, "id", prefix+strconv.Itoa(st.click))
			w.Byte(text.TagEnd)
		}
		w.Byte(text.TagEnd)
	}
	w.Byte(text.TagEnd)
}
