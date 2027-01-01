package bridge

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/ezchr/go-mcjava/text"
)

// Words of the server that move by themselves on a Java screen. In a line:
//
//	{flow #RRGGBB #RRGGBB ...}text{/}   the colours run through the text, as one wave over all lines
//	{shine #RRGGBB #RRGGBB ...}text{/}  the same, and a light runs over it
//	{fade #RRGGBB #RRGGBB ...}text{/}   from the first colour to the last, standing still
//	{pop}text                           the rest of the line lights up when it changes
//
// The text starts with its formats (§l bold, §m struck through). Everything else is a line as ever.

const (
	flowSpeed = 0.011 // of the colours' round, each tick
	flowCol   = 0.042
	flowRow   = 0.085
	shineRest = 34 // characters the light runs on beyond the text: the pause between two
	popTicks  = 16
)

var (
	paintTag   = regexp.MustCompile(`\{(flow|shine|fade)((?: #[0-9A-Fa-f]{6})+)\}(.*?)\{/\}`)
	popLight   = rgb{255, 226, 120}
	shineLight = rgb{255, 250, 232}
	codeRGB    = map[byte]rgb{'0': {0, 0, 0}, '1': {0, 0, 170}, '2': {0, 170, 0}, '3': {0, 170, 170}, '4': {170, 0, 0}, '5': {170, 0, 170},
		'6': {255, 170, 0}, '7': {170, 170, 170}, '8': {85, 85, 85}, '9': {85, 85, 255}, 'a': {85, 255, 85}, 'b': {85, 255, 255},
		'c': {255, 85, 85}, 'd': {255, 85, 255}, 'e': {255, 255, 85}, 'f': {255, 255, 255}}
)

type rgb [3]float64

func (a rgb) to(b rgb, k float64) rgb {
	for i := range a {
		a[i] += (b[i] - a[i]) * k
	}
	return a
}

// hex rounds a little, so neighbours are often the same and go as one piece.
func (a rgb) hex() string {
	var c [3]int
	for i, v := range a {
		c[i] = min(255, int(math.Round(v/5))*5)
	}
	return fmt.Sprintf("#%02X%02X%02X", c[0], c[1], c[2])
}

type paintPart struct {
	plain        text.Component
	runes        []rune // of a part that moves
	colours      []rgb
	shine, pop   bool
	fade         bool
	bold, strike text.Flag
	col          int
}

// paintLine is a line of the server's, read once and painted for each step.
type paintLine struct {
	raw   string
	parts []paintPart
	moves bool
	value string // what follows {pop}
}

func readPaint(raw string) paintLine {
	l := paintLine{raw: raw}
	s, value, pops := strings.Cut(raw, "{pop}")
	col := 0
	plain := func(s string) {
		if s != "" {
			l.parts = append(l.parts, paintPart{plain: legacy(s)})
			col += len([]rune(text.Strip(s)))
		}
	}
	at := 0
	for _, m := range paintTag.FindAllStringSubmatchIndex(s, -1) {
		plain(s[at:m[0]])
		at = m[1]
		pt := paintPart{shine: s[m[2]:m[3]] == "shine", fade: s[m[2]:m[3]] == "fade", col: col}
		for _, h := range strings.Fields(s[m[4]:m[5]]) {
			n, _ := strconv.ParseUint(h[1:], 16, 32)
			pt.colours = append(pt.colours, rgb{float64(n >> 16), float64(n >> 8 & 255), float64(n & 255)})
		}
		words := s[m[6]:m[7]]
		for {
			if rest, ok := strings.CutPrefix(words, "§l"); ok {
				pt.bold, words = text.On, rest
			} else if rest, ok := strings.CutPrefix(words, "§m"); ok {
				pt.strike, words = text.On, rest
			} else {
				break
			}
		}
		pt.runes = []rune(words)
		col += len(pt.runes)
		l.parts = append(l.parts, pt)
		l.moves = l.moves || !pt.fade
	}
	plain(s[at:])
	if pops {
		l.value = value
		base, words := codeRGB['f'], value
		if rest, ok := strings.CutPrefix(value, "§"); ok && rest != "" {
			if c, ok := codeRGB[rest[0]]; ok {
				base, words = c, rest[1:]
			}
		}
		l.parts = append(l.parts, paintPart{plain: legacy(value), pop: true, runes: []rune(text.Strip(words)), colours: []rgb{base}})
	}
	return l
}

// paint is the line in row at a tick; changed is how long ago its value did.
func (l *paintLine) paint(row, tick, changed int) text.Component {
	out := text.Component{}
	for i := range l.parts {
		pt := &l.parts[i]
		switch {
		case pt.pop && changed < popTicks:
			k := 1 - float64(changed)/popTicks
			out.Extra = append(out.Extra, text.Component{Text: string(pt.runes), Color: pt.colours[0].to(popLight, k).hex()})
		case pt.runes == nil || pt.pop:
			out.Extra = append(out.Extra, pt.plain)
		default:
			out.Extra = append(out.Extra, pt.flow(row, tick)...)
		}
	}
	return out
}

func (pt *paintPart) flow(row, tick int) []text.Component {
	var out []text.Component
	light := math.Mod(float64(tick)*0.55, float64(len(pt.runes)+shineRest)) - 4
	n := float64(len(pt.colours))
	for i := 0; i < len(pt.runes); {
		size := 1
		if pt.strike == text.On {
			size = min(3, len(pt.runes)-i)
		}
		at := float64(pt.col+i)*flowCol + float64(row)*flowRow - float64(tick)*flowSpeed
		at = (at - math.Floor(at)) * n
		if pt.fade {
			at = float64(i) * (n - 1) / float64(max(1, len(pt.runes)-1))
		}
		from := int(at) % len(pt.colours)
		c := pt.colours[from].to(pt.colours[(from+1)%len(pt.colours)], at-math.Floor(at))
		if pt.shine {
			c = c.to(shineLight, math.Exp(-math.Pow((float64(i)-light)/1.7, 2)))
		}
		h, words := c.hex(), string(pt.runes[i:i+size])
		if last := len(out) - 1; last >= 0 && out[last].Color == h {
			out[last].Text += words
		} else {
			out = append(out, text.Component{Text: words, Color: h, Bold: pt.bold, Strikethrough: pt.strike})
		}
		i += size
	}
	return out
}
