package javapack

import (
	"slices"
	"testing"
)

// Bold and italic stay over a colour code, a cut and a line break; only §r ends them.
func TestFormatGoesOn(t *testing.T) {
	got := perlinColorLines("§a§lone §btwo three\n§rfour", []string{"one two", "three", "four"})
	want := []string{"§a§lone §btwo", "§b§lthree", "§b§l§rfour"}
	if !slices.Equal(got, want) {
		t.Fatalf("lines of the engine: %q, want %q", got, want)
	}
	got = wrapText("§c§lred\nstill §eyellow\n§rplain", 0, textNormal)
	want = []string{"§c§lred", "§c§lstill §eyellow", "§e§l§rplain"}
	if !slices.Equal(got, want) {
		t.Fatalf("line breaks: %q, want %q", got, want)
	}
	for _, r := range textRuns(got[1], 0xFFFFFF) {
		if !r.Bold {
			t.Fatalf("not bold: %+v", r)
		}
	}
}

// A label of n lines has room for them, whether its height ends with the last line's letters or
// its whole line.
func TestLinesInALabel(t *testing.T) {
	for n := 1; n <= 4; n++ {
		for _, h := range []float64{float64(10*n - 2), float64(10 * n)} {
			if got := linesIn(h, textNormal); got != n {
				t.Errorf("%v high: %d lines, want %d", h, got, n)
			}
		}
	}
}

// A line that starts with spaces keeps its colours at their letters.
func TestPerlinColorLinesIndent(t *testing.T) {
	text := "  \n  §aCommon §7Key: §a7 \n\n  §6Epic §7Key: §65"
	got := perlinColorLines(text, []string{"  ", "  Common Key: 7 ", "", "  Epic Key: 5"})
	want := []string{"  ", "  §aCommon §7Key: §a7 ", "§a", "§a  §6Epic §7Key: §65"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: %q, want %q", i, got[i], want[i])
		}
	}
}
