package javapack

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// The letters of drawn screens other than Java's own: a pack's font/default8.png (it replaces the
// game's letters on Bedrock) and the MinecraftTen font of titles. Java has neither, so the
// converted pack carries them as bitmap fonts. A text size (textNormal, ...) holds the number of
// its letters above its low two bits, so everything that measures text by its size measures the
// letters it is drawn with.

// letterFace is a set of letters: their advances at the three text sizes.
type letterFace struct {
	adv  [3]map[rune]int
	ten  bool
	uni  bool      // the game's Unicode pages, for wide labels (uidraw_uni.go)
	tall bool      // the game's own, in cells taller than the letters (uidraw_default8.go)
	png  []byte    // a pack's letters, or the game's
	pngs [3][]byte // MinecraftTen: drawn for each text size
	rows []string
	over float64 // MinecraftTen: the room over its capitals in the cell, GUI pixels
	ttf  []byte  // MinecraftTen: the font file, to draw it again (paintTen)
	// more are the game's letters for what a pack's own lack (adv has them too).
	more *letterFace
}

var faces struct {
	sync.RWMutex
	list []*letterFace // faces[id-1]
	ids  map[[32]byte]int
}

func sizeOf(ts int) int { return ts & 3 }

func withFace(ts, id int) int { return ts&3 | id<<2 }

func faceOf(ts int) *letterFace {
	if ts>>2 == 0 {
		return nil
	}
	faces.RLock()
	defer faces.RUnlock()
	return faces.list[ts>>2-1]
}

// addFace is the number of the letters made from data (0: they cannot be read).
func addFace(data []byte, read func([]byte) *letterFace) int {
	k := sha256.Sum256(data)
	faces.Lock()
	defer faces.Unlock()
	if id, ok := faces.ids[k]; ok {
		return id
	}
	id := 0
	if f := read(data); f != nil {
		faces.list = append(faces.list, f)
		id = len(faces.list)
	}
	if faces.ids == nil {
		faces.ids = map[[32]byte]int{}
	}
	faces.ids[k] = id
	return id
}

// facesOf are the numbers of the packs' own letters (the game's, beyond ASCII, for what those
// lack or without them), of the MinecraftTen letters and of the Unicode pages' (0: none).
func facesOf(game *Source, packs []*Source) (letters, ten, uni int) {
	for i := len(packs) - 1; i >= 0 && letters == 0; i-- {
		if data, ok := packs[i].File("font/default8.png"); ok {
			letters = addFace(data, readLetters)
		}
	}
	gameFile := func(name string) ([]byte, bool) {
		if game != nil {
			if data, ok := game.File("font/" + name); ok {
				return data, true
			}
		}
		_, fonts := perlinFind()
		if fonts == "" {
			return nil, false
		}
		data, err := os.ReadFile(filepath.Join(fonts, "font", name))
		return data, err == nil
	}
	own := gameLetters(gameFile)
	uni = uniLetters(func(name string) ([]byte, bool) {
		for i := len(packs) - 1; i >= 0; i-- {
			if data, ok := packs[i].File("font/" + name); ok {
				return data, true
			}
		}
		return gameFile(name)
	})
	if letters == 0 {
		letters = own
	} else if own != 0 {
		letters = withMore(letters, own)
	}
	all := packs
	if game != nil {
		all = append([]*Source{game}, packs...)
	}
	for i := len(all) - 1; i >= 0 && ten == 0; i-- {
		for _, n := range []string{"font/minecraft-ten.ttf", "font/minecraftten.ttf"} {
			if data, ok := all[i].File(n); ok && ten == 0 {
				ten = addFace(data, readTen)
			}
		}
	}
	if ten == 0 {
		if _, fonts := perlinFind(); fonts != "" {
			if data, err := os.ReadFile(filepath.Join(fonts, "font", "minecraft-ten.ttf")); err == nil {
				ten = addFace(data, readTen)
			}
		}
	}
	return letters, ten, uni
}

// readLetters reads a default8.png: 16 x 16 cells in Bedrock's order (default8Rows: accented
// letters and signs in the rows Java's ascii.png leaves empty, ASCII and the box signs where
// Java has them). A character it leaves empty stays the client's.
func readLetters(data []byte) *letterFace {
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil || src.Bounds().Dx() != src.Bounds().Dy() || src.Bounds().Dx()%16 != 0 || src.Bounds().Dx() > 1024 {
		return nil
	}
	img := toNRGBA(src)
	c := img.Bounds().Dx() / 16
	f := &letterFace{png: data}
	for i := range f.adv {
		f.adv[i] = map[rune]int{}
	}
	n := 0
	for row, chars := range default8Rows {
		out := make([]rune, 0, 16)
		for col, r := range []rune(chars) {
			w := 0
			if r != ' ' && r != '§' && col < 16 { // § starts a code, it is never drawn
				at := img.Bounds().Min.Add(image.Pt(col*c, row*c))
				w = inkWidth(img, image.Rectangle{Min: at, Max: at.Add(image.Pt(c, c))})
			}
			if w == 0 {
				r = 0
			} else {
				n++
				for i, h := range []int{8, 6, 12} {
					f.set(i, r, w, h, c)
				}
			}
			out = append(out, r)
		}
		f.rows = append(f.rows, string(out))
	}
	if n == 0 {
		return nil
	}
	return f
}

func toNRGBA(src image.Image) *image.NRGBA {
	b := src.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := range b.Dy() {
		for x := range b.Dx() {
			out.Set(x, y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}

// inkWidth is the width of a cell up to its last column that is not empty.
func inkWidth(img *image.NRGBA, r image.Rectangle) int {
	for x := r.Max.X - 1; x >= r.Min.X; x-- {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			if img.NRGBAAt(x, y).A != 0 {
				return x - r.Min.X + 1
			}
		}
	}
	return 0
}

// set notes a letter w pixels wide in a cell of side cell drawn h GUI pixels tall: the advance the
// client gives it (BitmapProvider: the same rounding, or what follows on the line moves).
func (f *letterFace) set(ts int, r rune, w, h, cell int) {
	f.adv[ts][r] = int(0.5+float32(w)*(float32(h)/float32(cell))) + 1
}

// tenCell is the side of a MinecraftTen letter's cell in GUI pixels, tenDetail its pixels per GUI
// pixel; tenRise is the baseline under the cell's top.
const (
	tenCell   = 12
	tenDetail = 3
	tenRise   = 9
)

const tenChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789!\"#$%&'()*+,-./:;<=>?@[\\]^_{|}~"

// tenHeight is the height of a MinecraftTen letter's cell at a text size, GUI pixels.
func tenHeight(ts int) int { return []int{tenCell, tenCell * 3 / 4, tenCell * 3 / 2}[ts] }

// readTen draws the letters of the MinecraftTen font file (it has capitals only): the font's
// line in 63/64 of 8 pixels, a third larger. Each text size has its own picture: the client
// leaves out pixels of one it shrinks, which closes the thin letters.
func readTen(data []byte) *letterFace { return readTenAt(data, false, 0) }

// readTenAt with game draws the letters at the size the game's renderer does (10 units to the
// em, the baseline 9.84 units under the cell's top), for paint list text. A cell other than 0 is
// the one height of all its sizes, in GUI pixels.
func readTenAt(data []byte, game bool, cell int) *letterFace {
	t := readTTF(data)
	if t == nil {
		return nil
	}
	f := &letterFace{ten: true, over: tenRise, ttf: data}
	chars := []rune(tenChars)
	for len(chars)%16 != 0 {
		chars = append(chars, 0)
	}
	outlines := make([][][4]float64, len(chars))
	n := 0
	for i, r := range chars {
		if segs, ok := t.outline(r); ok && r != 0 {
			outlines[i] = segs
			n++
		} else {
			chars[i] = 0
		}
	}
	if n < 26 {
		return nil
	}
	for i := 0; i < len(chars); i += 16 {
		f.rows = append(f.rows, string(chars[i:i+16]))
	}
	for ts := range f.adv {
		f.adv[ts] = map[rune]int{}
		h, detail := tenHeight(ts), tenDetail
		if cell > 0 {
			if ts > 0 {
				f.adv[ts], f.pngs[ts] = f.adv[0], f.pngs[0]
				continue
			}
			if h = cell; h > tenCell {
				detail = 2 // the client keeps a picture per offset
			}
		}
		c := h * detail
		k := float64(h) / tenCell
		per := k * 63 / 64 * 8 * 4 / 3 / float64(t.ascent-t.descent) // GUI pixels per font unit
		rise := float64(tenRise)
		if game && t.upem > 0 {
			per, rise = k*10/float64(t.upem), 9.84
		}
		img := image.NewNRGBA(image.Rect(0, 0, 16*c, len(chars)/16*c))
		for i, r := range chars {
			if r == 0 {
				continue
			}
			at := image.Pt(i%16*c, i/16*c)
			for y := range c {
				for x := range c {
					in := 0 // of 16 points in the pixel
					for s := range 16 {
						fx := (float64(x) + (float64(s%4)+0.5)/4) / float64(detail) / per
						fy := (rise*k - (float64(y)+(float64(s/4)+0.5)/4)/float64(detail)) / per
						if winding(outlines[i], fx, fy) != 0 {
							in++
						}
					}
					if in >= 3 {
						img.SetNRGBA(at.X+x, at.Y+y, color.NRGBA{255, 255, 255, uint8(in * 255 / 16)})
					}
				}
			}
			for y := 0; ts == textNormal && r == 'H' && y < tenRise*detail && y < c; y++ {
				if inkWidth(img, image.Rect(at.X, at.Y+y, at.X+c, at.Y+y+1)) > 0 {
					f.over = float64(y) / float64(detail)
					break
				}
			}
			f.set(ts, r, inkWidth(img, image.Rectangle{Min: at, Max: at.Add(image.Pt(c, c))}), h, c)
		}
		var w bytes.Buffer
		if encodePNG(&w, img) != nil {
			return nil
		}
		f.pngs[ts] = w.Bytes()
	}
	return f
}

// winding is the winding number of the outline's lines (x0, y0, x1, y1) round a point.
func winding(segs [][4]float64, x, y float64) int {
	n := 0
	for _, s := range segs {
		if (s[1] <= y) == (s[3] <= y) {
			continue
		}
		if s[0]+(y-s[1])/(s[3]-s[1])*(s[2]-s[0]) > x {
			if s[3] > s[1] {
				n++
			} else {
				n--
			}
		}
	}
	return n
}

// ttf is as much of a TrueType font as its simple outlines need.
type ttf struct {
	glyf, loca      []byte
	long            bool
	ascent, descent int
	upem            int // font units in an em
	index           map[rune]int
}

func readTTF(d []byte) (t *ttf) {
	defer func() {
		if recover() != nil { // a table shorter than it says
			t = nil
		}
	}()
	u16 := func(b []byte, i int) int { return int(binary.BigEndian.Uint16(b[i:])) }
	i16 := func(b []byte, i int) int { return int(int16(binary.BigEndian.Uint16(b[i:]))) }
	tab := map[string][]byte{}
	for i := range u16(d, 4) {
		e := d[12+16*i:]
		off, n := binary.BigEndian.Uint32(e[8:]), binary.BigEndian.Uint32(e[12:])
		tab[string(e[:4])] = d[off : off+n]
	}
	t = &ttf{glyf: tab["glyf"], loca: tab["loca"], long: u16(tab["head"], 50) == 1,
		ascent: i16(tab["hhea"], 4), descent: i16(tab["hhea"], 6), upem: u16(tab["head"], 18), index: map[rune]int{}}
	cm := tab["cmap"]
	for i := range u16(cm, 2) {
		s := cm[binary.BigEndian.Uint32(cm[4+8*i+4:]):]
		if u16(s, 0) != 4 {
			continue
		}
		n := u16(s, 6)
		for k := 0; k < n; k += 2 {
			end, start := u16(s, 14+k), u16(s, 16+n+k)
			delta, ro := u16(s, 16+2*n+k), u16(s, 16+3*n+k)
			for c := start; c <= end && c < 0x250; c++ {
				g := c
				if ro != 0 {
					if g = u16(s, 16+3*n+k+ro+2*(c-start)); g == 0 {
						continue
					}
				}
				t.index[rune(c)] = (g + delta) & 0xFFFF
			}
		}
	}
	if t.glyf == nil || t.ascent <= t.descent || len(t.index) == 0 {
		return nil
	}
	return t
}

// outline is a character's outline as lines (font units); a glyph made of others is not read.
func (t *ttf) outline(r rune) (segs [][4]float64, ok bool) {
	defer func() {
		if recover() != nil {
			segs, ok = nil, false
		}
	}()
	i, ok := t.index[r]
	if !ok || i == 0 {
		return nil, false
	}
	at := func(i int) int {
		if t.long {
			return int(binary.BigEndian.Uint32(t.loca[4*i:]))
		}
		return 2 * int(binary.BigEndian.Uint16(t.loca[2*i:]))
	}
	g := t.glyf[at(i):at(i+1)]
	if len(g) == 0 {
		return nil, false
	}
	nc := int(int16(binary.BigEndian.Uint16(g)))
	if nc <= 0 {
		return nil, false
	}
	ends := make([]int, nc)
	for k := range ends {
		ends[k] = int(binary.BigEndian.Uint16(g[10+2*k:]))
	}
	p := 10 + 2*nc
	p += 2 + int(binary.BigEndian.Uint16(g[p:]))
	n := ends[nc-1] + 1
	flags := make([]byte, 0, n)
	for len(flags) < n {
		f := g[p]
		p++
		flags = append(flags, f)
		if f&8 != 0 {
			for range g[p] {
				flags = append(flags, f)
			}
			p++
		}
	}
	coord := func(short, same byte) []float64 {
		out := make([]float64, n)
		v := 0
		for k := range n {
			switch {
			case flags[k]&short != 0:
				if flags[k]&same != 0 {
					v += int(g[p])
				} else {
					v -= int(g[p])
				}
				p++
			case flags[k]&same == 0:
				v += int(int16(binary.BigEndian.Uint16(g[p:])))
				p += 2
			}
			out[k] = float64(v)
		}
		return out
	}
	xs := coord(2, 16)
	ys := coord(4, 32)
	from := 0
	for _, end := range ends {
		type pt struct {
			x, y float64
			on   bool
		}
		var ps []pt
		for k := from; k <= end; k++ {
			c := pt{xs[k], ys[k], flags[k]&1 != 0}
			if len(ps) > 0 && !c.on && !ps[len(ps)-1].on {
				l := ps[len(ps)-1]
				ps = append(ps, pt{(l.x + c.x) / 2, (l.y + c.y) / 2, true})
			}
			ps = append(ps, c)
		}
		from = end + 1
		if len(ps) < 3 {
			continue
		}
		if !ps[0].on {
			l := ps[len(ps)-1]
			if !l.on {
				l = pt{(l.x + ps[0].x) / 2, (l.y + ps[0].y) / 2, true}
			}
			ps = append([]pt{l}, ps...)
		}
		ps = append(ps, ps[0])
		cur := ps[0]
		line := func(x, y float64) {
			segs = append(segs, [4]float64{cur.x, cur.y, x, y})
			cur.x, cur.y = x, y
		}
		for k := 1; k < len(ps); k++ {
			if ps[k].on || k+1 >= len(ps) {
				line(ps[k].x, ps[k].y)
				continue
			}
			a, c, e := cur, ps[k], ps[k+1]
			for s := 1; s <= 6; s++ {
				u := float64(s) / 6
				line((1-u)*(1-u)*a.x+2*u*(1-u)*c.x+u*u*e.x, (1-u)*(1-u)*a.y+2*u*(1-u)*c.y+u*u*e.y)
			}
			k++
		}
	}
	return segs, true
}

// uiMinDY is the least offset of a text's fonts, under 0 for one that can reach a third line
// (DrawAtlas.Compile); the client refuses an ascent over the height.
func uiMinDY(ts, height int) int {
	if ts == textSmall {
		return 0
	}
	return max(7-height, 1-uiRow)
}

// tenFont is the font of MinecraftTen text of size ts, dy pixels below a line's top.
func tenFont(ts, dy int) string {
	return Namespace + ":" + []string{"ut", "uv", "uw"}[sizeOf(ts)] + strconv.Itoa(dy)
}

// tenLabel is a label's lines and text size in the MinecraftTen letters, and the room those have
// over their capitals.
func tenLabel(lines []string, size, id int) ([]string, int, float64) {
	size = withFace(size, id)
	f := faceOf(size)
	out := make([]string, len(lines))
	for i, line := range lines {
		rs := []rune(line)
		var sb strings.Builder
		for j := 0; j < len(rs); j++ {
			if rs[j] == '§' && j+1 < len(rs) {
				sb.WriteString(string(rs[j : j+2]))
				j++
				continue
			}
			sb.WriteString(strings.ToUpper(string(rs[j])))
		}
		out[i] = sb.String()
	}
	k := []float64{1, smallText, largeText}[sizeOf(size)]
	return out, size, f.over * k
}

type letterSheet struct {
	file string
	rows []string
	// tall: cells half as high again as the letters, which sit at their bottom (accented.png).
	tall bool
}

// provider is the sheet's bitmap font provider for letters height pixels tall at ascent.
func (l letterSheet) provider(height, ascent int) map[string]any {
	if l.tall {
		height, ascent = height*3/2, ascent+height*3/8
	}
	return map[string]any{"type": "bitmap", "file": l.file, "height": height, "ascent": ascent, "chars": l.rows}
}

// clientLetterSheets are the client's own pictures of the letters the drawn text shifts.
func clientLetterSheets() []letterSheet {
	return []letterSheet{{file: "minecraft:font/ascii.png", rows: uiFontRows[0]},
		{file: "minecraft:font/nonlatin_european.png", rows: uiFontRows[1]},
		{file: "minecraft:font/accented.png", rows: uiAccentRows, tall: true}}
}

// letterRows are the pictures the text's letters are in: the pack's own and the game's over
// the client's.
func (b *builder) letterRows() []letterSheet {
	sheets := clientLetterSheets()
	f := faceOf(withFace(0, b.lib().letters))
	if f == nil {
		return sheets
	}
	own := []letterSheet{{file: Namespace + ":font/letters.png", rows: f.rows, tall: f.tall}}
	if f.more != nil {
		own = append(own, letterSheet{file: Namespace + ":font/letters2.png", rows: f.more.rows, tall: true})
	}
	if f.tall || f.more != nil {
		sheets = sheets[:2] // the game's letters have the accented ones
	}
	return append(own, sheets...)
}

// withMore is the number of a pack's letters with the game's for what they lack.
func withMore(pack, game int) int {
	f, g := faceOf(withFace(0, pack)), faceOf(withFace(0, game))
	key := append([]byte("more "+strconv.Itoa(game)+" "), f.png...)
	return addFace(key, func([]byte) *letterFace {
		out := *f
		out.more = g
		for ts := range out.adv {
			out.adv[ts] = maps.Clone(g.adv[ts])
			maps.Copy(out.adv[ts], f.adv[ts])
		}
		return &out
	})
}

// ownAdvances are the advances of the letters in f's own picture at size ts.
func (f *letterFace) ownAdvances(ts int) map[rune]int {
	if f.more == nil {
		return f.adv[ts]
	}
	m := map[rune]int{}
	for _, row := range f.rows {
		for _, r := range row {
			if r != 0 {
				m[r] = f.adv[ts][r]
			}
		}
	}
	return m
}

func (b *builder) letterProviders(height, ascent int) []map[string]any {
	var ps []map[string]any
	for _, l := range b.letterRows() {
		ps = append(ps, l.provider(height, ascent))
	}
	return ps
}

// writeFaces writes the letters' pictures and the fonts of the MinecraftTen text and of wide
// labels.
func (b *builder) writeFaces() {
	plan := b.lib().paintPlan()
	if plan != nil {
		b.writePaintFonts(plan)
	}
	b.writeUni(plan)
	if f := faceOf(withFace(0, b.lib().letters)); f != nil {
		b.files["assets/"+Namespace+"/textures/font/letters.png"] = f.png
		if f.more != nil {
			b.files["assets/"+Namespace+"/textures/font/letters2.png"] = f.more.png
		}
	}
	f := faceOf(withFace(0, b.lib().ten))
	if f == nil {
		return
	}
	for ts := range f.pngs {
		if ts == textLarge && b.in.MenuSize == MenuSmall {
			continue
		}
		sheet := "font/ten" + strconv.Itoa(ts) + ".png"
		b.files["assets/"+Namespace+"/textures/"+sheet] = f.pngs[ts]
		h := tenHeight(ts)
		for dy := uiMinDY(ts, h); dy <= uiMaxDY; dy++ {
			base := 7 - dy // the cell from the line's top
			space := []int{4, smallAdvance(4), largeAdvance(4)}[ts]
			adv := map[string]float64{" ": float64(space)}
			if plan != nil {
				adv = moveAdvances(adv)
			}
			ps := []map[string]any{{"type": "space", "advances": adv},
				{"type": "bitmap", "file": Namespace + ":" + sheet, "height": h, "ascent": base, "chars": f.rows}}
			ps = append(ps, b.letterProviders([]int{8, 6, 12}[ts], min(base, []int{8, 6, 12}[ts]))...)
			ps = append(ps, map[string]any{"type": "reference", "id": "minecraft:include/unifont"})
			data, _ := json.Marshal(map[string]any{"providers": ps})
			b.files["assets/"+strings.Replace(tenFont(ts, dy), ":", "/font/", 1)+".json"] = data
		}
	}
}
