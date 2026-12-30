package javapack

import (
	"slices"
	"testing"
)

// A nine-slice lower than its two borders: the bottom one lies over the top one.
func TestNineLowerThanItsBorders(t *testing.T) {
	ni := &nineInfo{sh: 6, t: 2, b: 2}
	for h, want := range map[int][]int{1: {5}, 2: {4, 5}, 3: {0, 4, 5}, 4: {0, 1, 4, 5}, 5: {0, 1, 2, 4, 5}} {
		var got []int
		for k := range h {
			got = append(got, ni.srcRow(k, h))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%d high: rows %v, want %v", h, got, want)
		}
	}
}

// A tab's slanted end is made at every width forms asked for, however many titles there are.
func TestVariedSizesWantedFirst(t *testing.T) {
	wanted, seen := map[[2]int]bool{}, map[[2]int]bool{{30, 9}: true}
	for w := 40; w < 140; w++ {
		wanted[[2]int{w, 18}] = true
	}
	if got := variedSizes(wanted, seen); len(got) != 101 || !wanted[got[0]] {
		t.Errorf("%d sizes from %v", len(got), got[0])
	}
	if got := variedSizes(nil, seen); len(got) != 1 {
		t.Errorf("seen: %v", got)
	}
}
