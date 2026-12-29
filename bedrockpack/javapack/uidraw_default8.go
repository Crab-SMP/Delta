package javapack

import (
	"bytes"
	"encoding/json"
	"image"
	"image/draw"
	"image/png"
	"strconv"
	"sync"
)

// The game's own letters (font/default8.png of the game, not of a pack): 16 columns of cells
// taller than the letters, the further rows in default8_1.png and default8_2.png.

// default8Rows are the characters of those cells, row by row.
var default8Rows = [16]string{
	"\u00c0\u00c1\u00c2\u00c8\u00ca\u00cb\u00cd\u00d3\u00d4\u00d5\u00da\u00df\u00e3\u00f5\u011f\u0130",
	"\u0131\u0152\u0153\u015e\u015f\u0174\u0175\u017e\u0207\u00a7\u00a9\u2122\u00ae\u2013\u2018\u2019",
	" !\"#$%&'()*+,-./",
	"0123456789:;<=>?",
	"@ABCDEFGHIJKLMNO",
	"PQRSTUVWXYZ[\\]^_",
	"`abcdefghijklmno",
	"pqrstuvwxyz{|}~\u201c",
	"\u00c7\u00fc\u00e9\u00e2\u00e4\u00e0\u00e5\u00e7\u00ea\u00eb\u00e8\u00ef\u00ee\u00ec\u00c4\u00c5",
	"\u00c9\u00e6\u00c6\u00f4\u00f6\u00f2\u00fb\u00f9\u00ff\u00d6\u00dc\u00a2\u00a3\u00a5\u20a7\u0192",
	"\u00e1\u00ed\u00f3\u00fa\u00f1\u00d1\u00aa\u00ba\u00bf\u201d\u00ac\u00bd\u00bc\u00a1\u00ab\u00bb",
	"\u2591\u2592\u2593\u2502\u2524\u2561\u2562\u2556\u2555\u2563\u2551\u2557\u255d\u255c\u255b\u2510",
	"\u2514\u2534\u252c\u251c\u2500\u253c\u255e\u255f\u255a\u2554\u2569\u2566\u2560\u2550\u256c\u2567",
	"\u2568\u2564\u2565\u2559\u2558\u2552\u2553\u256b\u256a\u2518\u250c\u2588\u2584\u258c\u2590\u2580",
	"\u03b1\u03b2\u0393\u03c0\u03a3\u03c3\u03bc\u03c4\u03a6\u0398\u03a9\u03b4\u221e\u2205\u2208\u2229",
	"\u2261\u00b1\u2265\u2264\u2320\u2321\u00f7\u2248\u00b0\u2219\u00b7\u221a\u207f\u00b2\u25a0\u2014",
}

var default8Set = sync.OnceValue(func() map[rune]bool {
	m := map[rune]bool{}
	for _, row := range default8Rows {
		for _, r := range row {
			m[r] = true
		}
	}
	return m
})

// gameLetters is the number of the letters of the game's default8 sheets (0: not there). Only
// those beyond ASCII are taken: the client's own ASCII is the same letters, while what it has
// for the rest is other shapes and widths (the middle dot), or cells a shifted font cannot hold
// all of (accented.png, 2 MB a font). file reads a file of the game's font folder.
func gameLetters(file func(name string) ([]byte, bool)) int {
	meta, ok := file("default8.json")
	first, ok2 := file("default8.png")
	if !ok || !ok2 {
		return 0
	}
	key, sheets := append(append([]byte("default8"), meta...), first...), [][]byte{first}
	for n := 1; n < 16; n++ {
		b, ok := file("default8_" + strconv.Itoa(n) + ".png")
		if !ok {
			break
		}
		key, sheets = append(key, b...), append(sheets, b)
	}
	return addFace(key, func([]byte) *letterFace { return readGameLetters(meta, sheets) })
}

// readGameLetters packs the Latin letters and signs beyond ASCII into a sheet of their own.
func readGameLetters(meta []byte, sheets [][]byte) *letterFace {
	var m struct {
		Height int `json:"ascii_character_height"`
		Offset int `json:"ascii_character_y_offset"`
	}
	if json.Unmarshal(meta, &m) != nil {
		return nil
	}
	var cells []*image.NRGBA
	var runes []rune
	cw, row := 0, 0
	for _, data := range sheets {
		c, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || c.Width%16 != 0 || c.Width > 1024 || c.Height > 4096 || cw != 0 && c.Width != 16*cw {
			return nil
		}
		cw = c.Width / 16
		// Cells half as high again as wide, drawn that half above the line: what the fonts'
		// providers are written for (letterSheet.tall).
		if m.Height*2 != cw*3 || m.Offset*8 != -cw*3 {
			return nil
		}
		src, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		img := toNRGBA(src)
		for y := 0; y+m.Height <= img.Bounds().Dy() && row < len(default8Rows); y, row = y+m.Height, row+1 {
			for x, r := range []rune(default8Rows[row]) {
				at := image.Rect(x*cw, y, (x+1)*cw, y+m.Height)
				// Latin letters, punctuation and currency signs: the boxes and Greek of the
				// sheet are not worth their memory in every font (the client draws them).
				if (r > 127 && r < 0x370 || r >= 0x2000 && r < 0x2150) && inkWidth(img, at) > 0 {
					cells, runes = append(cells, img.SubImage(at).(*image.NRGBA)), append(runes, r)
				}
			}
		}
	}
	if len(runes) == 0 {
		return nil
	}
	f := &letterFace{tall: true}
	for i := range f.adv {
		f.adv[i] = map[rune]int{}
	}
	out := image.NewNRGBA(image.Rect(0, 0, 16*cw, (len(runes)+15)/16*m.Height))
	line := make([]rune, 0, 16)
	for i, r := range runes {
		at := image.Pt(i%16*cw, i/16*m.Height)
		draw.Draw(out, image.Rectangle{at, at.Add(image.Pt(cw, m.Height))}, cells[i], cells[i].Bounds().Min, draw.Src)
		w := inkWidth(cells[i], cells[i].Bounds())
		for ts, h := range []int{8, 6, 12} {
			f.set(ts, r, w, h, cw)
		}
		if line = append(line, r); len(line) == 16 || i == len(runes)-1 {
			for len(line) < 16 {
				line = append(line, 0)
			}
			f.rows, line = append(f.rows, string(line)), line[:0]
		}
	}
	var buf bytes.Buffer
	if png.Encode(&buf, out) != nil {
		return nil
	}
	f.png = buf.Bytes()
	return f
}
