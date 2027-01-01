package bridge

import "testing"

func TestFitButtons(t *testing.T) {
	short, long := formButton{label: "§aYes\nTeleport to a place that is far away from here"}, formButton{label: "§aVisit Store to Purchase §8| §fstore.crabsmp.net"}
	if w := fitButtons([]formButton{short}, 1); w != 0 {
		t.Errorf("a short name makes the button %d wide", w)
	}
	if w := fitButtons([]formButton{short, long}, 1); w < 230 || w > 290 {
		t.Errorf("a long text gets %d", w)
	}
	if w := fitButtons([]formButton{long, long}, 2); w != 170 {
		t.Errorf("two in a row get %d each", w)
	}
}
