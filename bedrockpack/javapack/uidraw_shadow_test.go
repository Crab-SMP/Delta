package javapack

import (
	"strings"
	"testing"
)

func TestDrawnTextShadow(t *testing.T) {
	a := &DrawAtlas{}
	dl := &DrawList{W: 100, H: 9, Texts: []DrawText{
		{X: 0, Y: 0, W: 20, Text: "ab", Color: [3]float64{1, 1, 1}, Shadow: true},
		{X: 30, Y: 0, W: 20, Text: "cd", Color: [3]float64{1, 1, 1}},
	}, Ops: []int{-1, -2}}
	c := a.Compile(dl)
	got := map[string]uint32{}
	for _, l := range c.Lines {
		for _, r := range l {
			for _, s := range []string{"ab", "cd"} {
				if strings.Contains(r.Text, s) {
					got[s] = r.ShadowARGB()
				}
			}
		}
	}
	if got["ab"] != 0xFF3F3F3F || got["cd"] != 0 {
		t.Fatalf("shadows: %#v", got)
	}
}
