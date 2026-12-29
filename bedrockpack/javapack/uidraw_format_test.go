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
