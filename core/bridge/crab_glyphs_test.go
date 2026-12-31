package bridge

import "testing"

func TestWhiteGlyphs(t *testing.T) {
	for in, want := range map[string]string{
		"§cplain":           "§cplain",
		"§5\ue101 §aXbox":   "§5§f\ue101 §r§aXbox",
		"§c§lHi\ue102there": "§c§lHi§f\ue102§r§c§lthere",
		"\ue102\ue103 a":    "§f\ue102\ue103 §ra",
		"§c20\ue102":        "§c20§f\ue102",
	} {
		if got := whiteGlyphs(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
