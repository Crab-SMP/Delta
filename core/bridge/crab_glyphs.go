package bridge

import (
	"strings"

	"github.com/ezchr/go-mcjava/text"
)

// legacy turns a Bedrock text into a Java component. The icons of a pack's glyph sheets (private use characters)
// keep their own colours on Bedrock whatever colour the text around them has; Java multiplies them by it, so each
// is drawn in white and the colour comes back after it.
func legacy(s string) text.Component { return text.Legacy(whiteGlyphs(s), text.Bedrock) }

func isGlyph(r rune) bool { return r >= 0xe000 && r <= 0xf8ff }

func whiteGlyphs(s string) string {
	if !strings.ContainsAny(s, "\xee\xef") && !strings.ContainsFunc(s, isGlyph) {
		return s
	}
	var b strings.Builder
	colour, formats, white := "", "", false
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == '§' && i+1 < len(rs) {
			c := string(rs[i : i+2])
			i++
			switch rs[i] {
			case 'r':
				colour, formats = "", ""
			case 'k', 'l', 'o':
				formats += c
			default:
				colour = c
			}
			if white {
				continue // told when the next character needs it
			}
			b.WriteString(c)
			continue
		}
		if glyph := isGlyph(r); glyph && !white {
			b.WriteString("§f")
			white = true
		} else if !glyph && white && r != ' ' {
			if colour == "" {
				b.WriteString("§r")
			} else {
				b.WriteString("§r" + colour)
			}
			b.WriteString(formats)
			white = false
		}
		b.WriteRune(r)
	}
	return b.String()
}
