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
