package javapack

import "encoding/json"

// The layout helper's paint list: what its engine's own renderer would paint of a screen, asked
// for with "paint" in the layout request and given by a helper whose load reply names the
// feature "paint". Coordinates are GUI pixels of a canvas of W x H at GUI scale Gs, on the
// renderer's own whole pixels; colours are 0xAABBGGRR, alpha the final one.

// paintList is a layout reply's "paint".
type paintList struct {
	W, H  int
	Gs    float64    `json:"gs"`
	Tex   []paintTex `json:"tex"`
	Ops   []paintOp  `json:"ops"`
	NoTex []string   `json:"notex"`
}

// paintTex is a picture the ops name: [ref, file system, width, height] in texels.
type paintTex struct {
	Ref, FS string
	W, H    int
}

func (t *paintTex) UnmarshalJSON(b []byte) error {
	a := []any{&t.Ref, &t.FS, &t.W, &t.H}
	return json.Unmarshal(b, &a)
}

// The kinds of paint op.
const (
	paintQuad     = "q" // a part of a picture: D, S, Col, F, Clip, U
	paintText     = "t" // a label's glyphs: Face, Height, Shadow, G, Clip
	paintFill     = "f" // a solid rect: D, Col
	paintGradient = "g" // D, Col to Col2 along Dir ("x" or "y"), Clip
	paintOther    = "x" // a custom renderer with no recorded paint (R), D, Clip
)

// The bits of a quad's F.
const (
	quadBilinear = 1 << iota
	quadGray
)

// The bits of a glyph's flags.
const (
	glyphBold       = 1 << iota // the second copy is not listed
	glyphItalic                 //
	glyphFromPage               // from a unicode page, not the ascii sheet
	glyphIcon                   // a picture of a private-use page
	glyphObfuscated             // the code point is the text's own, not the random one shown
)

// paintOp is one operation, in paint order. Ops of one control (C, an index into the reply's
// controls) follow each other.
type paintOp struct {
	O    string      `json:"o"`
	C    int         `json:"c"`
	T    int         `json:"t"`    // quad: index into Tex
	D    [4]float64  `json:"d"`    // x, y, w, h before the clip
	S    [4]float64  `json:"s"`    // u, v, uw, vh in texels; a negative span flips
	Col  *uint32     `json:"col"`  // nil: white, opaque
	Col2 *uint32     `json:"col2"` //
	F    int         `json:"f"`
	Dir  string      `json:"dir"`
	Clip *[4]float64 `json:"clip"` // x0, y0, x1, y1, only when it cuts D
	U    []float64   `json:"u"`    // the quad without the control's clip: x, y, w, h, u, v, uw, vh
	Face string      `json:"face"` // text: the font face
	H    float64     `json:"h"`    // text: the letters' height in drawn pixels
	Sh   float64     `json:"sh"`   // text: the shadow's offset in drawn pixels, 0 none
	G    [][]float64 `json:"g"`    // text: [code point, x, y, w, colour, flags]
	R    string      `json:"r"`    // other: the renderer's name
}

// paintColour is an op's colour as 0xRRGGBB and its alpha.
func paintColour(c *uint32) (rgb uint32, alpha uint8) {
	if c == nil {
		return 0xFFFFFF, 255
	}
	v := *c
	return v&0xFF<<16 | v&0xFF00 | v>>16&0xFF, uint8(v >> 24)
}
