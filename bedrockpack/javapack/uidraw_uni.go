package javapack

import (
	"bytes"
	"encoding/json"
	"image"
	"image/draw"
	"image/png"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// A label with a character that the game's letter sheet lacks (an arrow, a tick) is written by
// the game wholly in the letters of its Unicode pages (font/glyph_XX.png) at half size, which
// are much narrower than its own. Java has those letters only in its unifont, which cannot be
// shifted within a line, so the converted pack carries the common ones of the pages as a sheet
// of their own (fonts delta:un<dy>), and such a label is measured and drawn with them.

// uniSymbols are the characters of the sheet beyond ASCII and Latin-1: the punctuation, arrows,
// shapes and signs servers write their menus with. Others of a label stay the client's.
const uniSymbols = "–—‘’‚“”„†‡•‣…‰′″‹›‼⁇⁈⁉€™ℹ" +
	"←↑→↓↔↕↖↗↘↙↩↪↺↻⇄⇆⇐⇑⇒⇓⇔⇦⇧⇨⇩" +
	"−∙√∞≈≠≤≥⋅⌀⌂⌘⌚⌛⏏⏩⏪⏫⏬⏭⏮⏯⏰⏱⏲⏳⏴⏵⏶⏷⏸⏹⏺" +
	"■□▪▫▬▮▯▰▱▲△▴▵▶▷▸▹►▻▼▽▾▿◀◁◂◃◄◅◆◇◈◉◊○◌◎●◐◑◒◓◘◙◦" +
	"☀☁☂☃☄★☆☉☎☐☑☒☔☕☘☝☠☢☣☮☯☰☹☺☻☼☽☾♀♂♔♕♖♗♘♙♚♛♜♝♞♟♠♡♢♣♤♥♦♧♨♩♪♫♬♭♮♯" +
	"⚀⚁⚂⚃⚄⚅⚐⚑⚒⚓⚔⚕⚖⚗⚙⚛⚜⚠⚡⚢⚣⚥⚪⚫⚰⚱⚽⚾⛀⛁⛂⛃⛄⛅⛈⛏⛑⛓⛔⛨⛩⛪⛰⛱⛲⛳⛴⛵⛺⛽" +
	"✀✁✂✃✄✅✆✇✈✉✊✋✌✍✎✏✐✑✒✓✔✕✖✗✘✙✚✛✜✝✞✟✠✡✢✣✤✥✦✧✨✩✪✫✬✭✮✯✰✱✲✳✴✵✶✷✸✹✺✻✼✽✾✿❀❁❂❃❄❅❆❇❈❉❊❋❌❍❎❏❐❑❒❓❔❕❖❗❘❙❚❛❜❝❞❡❢❣❤❥❦❧" +
	"➔➘➙➚➛➜➝➞➟➠➡➢➣➤➥➦➧➨➩➪➫➬➭➮➯➱➲➳➵➸➺➻➼➽➾⬅⬆⬇⬛⬜⭐⭕"

// wideLabel reports whether the game writes the label with its Unicode pages: it has a
// character past ASCII that is no icon and not in the letter sheet.
func wideLabel(s string) bool {
	for _, r := range s {
		if r > 127 && r != 0xa0 && r != '§' && (r < 0xe000 || r > 0xf8ff) && !default8Set()[r] {
			return true
		}
	}
	return false
}

// uniLetters is the number of the letters of the Unicode pages (0: not there). file reads a
// file of the font folder.
func uniLetters(file func(name string) ([]byte, bool)) int {
	pages := map[rune][]byte{}
	key := []byte("unicode pages")
	runes := uniRunes()
	for _, r := range runes {
		p := r >> 8
		if _, ok := pages[p]; ok {
			continue
		}
		data, ok := file("glyph_" + strings.ToUpper(strconv.FormatInt(int64(p)|0x100, 16)[1:]) + ".png")
		if !ok {
			data = nil
		}
		pages[p] = data
		key = append(key, data...)
	}
	if pages[0] == nil {
		return 0
	}
	return addFace(key, func([]byte) *letterFace { return readUniLetters(runes, pages) })
}

// uniRunes are the characters of the sheet.
func uniRunes() []rune {
	var out []rune
	for r := rune('!'); r <= '~'; r++ {
		out = append(out, r)
	}
	for r := rune(0xa1); r <= 0xff; r++ {
		if r != 0xad && r != '§' {
			out = append(out, r)
		}
	}
	return slices.Compact(append(out, []rune(uniSymbols)...))
}

// uniCell is the height of a letter's cell in the pages (and a wide one's width), twice the 8
// pixels it is drawn with.
const uniCell = 16

// readUniLetters packs the pages' letters into two sheets, each letter from its cell's left
// edge (Java measures it from there; the game leaves the empty columns out): the narrow ones
// in cells half as wide, as every font holding a sheet has all of it in memory.
func readUniLetters(runes []rune, pages map[rune][]byte) *letterFace {
	imgs := map[rune]*image.NRGBA{}
	for p, data := range pages {
		c, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || c.Width != 16*uniCell || c.Height != 16*uniCell {
			continue
		}
		if src, err := png.Decode(bytes.NewReader(data)); err == nil {
			imgs[p] = toNRGBA(src)
		}
	}
	type letter struct {
		r    rune
		from image.Rectangle
	}
	var narrow, wide []letter
	for _, r := range runes {
		img := imgs[r>>8]
		if img == nil {
			continue
		}
		at := image.Pt(int(r&15)*uniCell, int(r>>4&15)*uniCell)
		cell := image.Rectangle{at, at.Add(image.Pt(uniCell, uniCell))}
		w := inkWidth(img, cell)
		if w == 0 {
			continue
		}
		cell.Max.X = cell.Min.X + w
		for cell.Min.X < cell.Max.X-1 && inkWidth(img, image.Rect(cell.Min.X, cell.Min.Y, cell.Min.X+1, cell.Max.Y)) == 0 {
			cell.Min.X++
		}
		if cell.Dx() <= uniCell/2 {
			narrow = append(narrow, letter{r, cell})
		} else {
			wide = append(wide, letter{r, cell})
		}
	}
	if len(narrow) == 0 {
		return nil
	}
	f := &letterFace{uni: true}
	for i, space := range []int{4, smallAdvance(4), largeAdvance(4)} {
		f.adv[i] = map[rune]int{' ': space, 0xa0: space}
	}
	sheet := func(to *letterFace, letters []letter, cw int) bool {
		out := image.NewNRGBA(image.Rect(0, 0, 16*cw, (len(letters)+15)/16*uniCell))
		line := make([]rune, 0, 16)
		for i, l := range letters {
			at := image.Pt(i%16*cw, i/16*uniCell)
			draw.Draw(out, image.Rectangle{at, at.Add(l.from.Size())}, imgs[l.r>>8], l.from.Min, draw.Src)
			for ts, h := range []int{8, 6, 12} {
				f.set(ts, l.r, l.from.Dx(), h, uniCell)
			}
			if line = append(line, l.r); len(line) == 16 || i == len(letters)-1 {
				for len(line) < 16 {
					line = append(line, 0)
				}
				to.rows, line = append(to.rows, string(line)), line[:0]
			}
		}
		var buf bytes.Buffer
		if png.Encode(&buf, out) != nil {
			return false
		}
		to.png = buf.Bytes()
		return true
	}
	if !sheet(f, narrow, uniCell/2) {
		return nil
	}
	if len(wide) > 0 {
		f.more = &letterFace{}
		if !sheet(f.more, wide, uniCell) {
			return nil
		}
	}
	return f
}

// labelFace is size with the letters the label text is drawn in: the Unicode pages' for a wide
// label (in the text of normal size; the small one's pixels would not survive, and the sidebar
// has fonts of its own).
func (b *uiBuild) labelFace(size int, text string) int {
	if b.data.Side == nil && b.lib.uni != 0 && sizeOf(size) == textNormal && wideLabel(text) {
		return withFace(size, b.lib.uni)
	}
	return withFace(size, b.lib.letters)
}

// inSheet reports whether the letters of size ts have r in a picture of their own.
func inSheet(ts int, r rune) bool {
	f := faceOf(ts)
	if f == nil {
		return false
	}
	_, ok := f.adv[sizeOf(ts)][r]
	return ok
}

// uniFont is the font of a wide label's text, dy pixels below a line's top.
func uniFont(dy int) string { return Namespace + ":un" + strconv.Itoa(dy) }

// writeUni writes the wide labels' sheets and fonts; what they lack is the other text's font of
// the same offset.
// With paint list text (plan) the sheet has the characters of the pages it was seen to need too.
func (b *builder) writeUni(plan *paintPlan) {
	id := b.lib().uni
	if plan != nil {
		id = b.lib().paintUni(plan.Chars)
	}
	f := faceOf(withFace(0, id))
	if f == nil {
		return
	}
	sheets := map[string]*letterFace{"uni": f}
	if f.more != nil {
		sheets["uniwide"] = f.more
	}
	for name, s := range sheets {
		b.files["assets/"+Namespace+"/textures/font/"+name+".png"] = s.png
	}
	for dy := 0; dy <= uiMaxDY; dy++ {
		adv := map[string]float64{" ": 4, "\u00a0": 4}
		if plan != nil {
			adv = moveAdvances(adv)
		}
		ps := []map[string]any{{"type": "space", "advances": adv}}
		for _, name := range slices.Sorted(maps.Keys(sheets)) {
			ps = append(ps, map[string]any{"type": "bitmap", "file": Namespace + ":font/" + name + ".png", "height": 8, "ascent": 7 - dy, "chars": sheets[name].rows})
		}
		data, _ := json.Marshal(map[string]any{"providers": append(ps, map[string]any{"type": "reference", "id": UIFont(dy)})})
		b.files["assets/"+strings.Replace(uniFont(dy), ":", "/font/", 1)+".json"] = data
	}
}
