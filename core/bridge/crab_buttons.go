package bridge

import "strings"

// A dialog's button is 150 wide whatever it says, and a longer text slides to and fro in it. Buttons with more to say
// are made wider, all of a dialog alike.

const (
	usualButton = 150
	buttonEdge  = 12
	widestRow   = 340
)

// fontWidth is about what a line of Bedrock text takes in Java's font.
func fontWidth(s string) (n int) {
	bold := 0
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '§' && i+1 < len(rs):
			i++
			if rs[i] == 'l' {
				bold = 1
			} else if rs[i] == 'r' {
				bold = 0
			}
			continue
		case isGlyph(r):
			n += 10
			continue
		case strings.ContainsRune("i!,.:;|'", r):
			n += 2
		case r == 'l' || r == '`':
			n += 3
		case strings.ContainsRune(" It[]\"", r):
			n += 4
		case strings.ContainsRune("fk(){}<>*", r):
			n += 5
		default:
			n += 6
		}
		n += bold
	}
	return n
}

// fitButtons is the width that shows every button's text, 0 for the client's own.
func fitButtons(buttons []formButton, columns int32) int32 {
	need := 0
	for _, b := range buttons {
		first, _ := buttonLines(b.label)
		n := fontWidth(first) + buttonEdge
		if b.icon != 0 {
			n += 20
		}
		need = max(need, n)
	}
	if need <= usualButton {
		return 0
	}
	return int32(min(need, max(usualButton, widestRow/int(columns))))
}
