package bridge

import (
	"testing"

	"github.com/google/uuid"
)

func TestBedrockName(t *testing.T) {
	old := cfg.Options
	defer func() { cfg.Options = old }()
	cfg.Options = map[string]string{"name_prefix": "_"}
	id := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	for in, want := range map[string]string{"Ozorical": "_Ozorical", "FifteenLetters1": "_FifteenLetters1"} {
		if got := bedrockName(JavaPlayer{Name: in, UUID: id}); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
	long := bedrockName(JavaPlayer{Name: "SixteenCharName1", UUID: id})
	other := bedrockName(JavaPlayer{Name: "SixteenCharName1", UUID: uuid.New()})
	if len(long) != 16 || long[:11] != "_SixteenCh " || long == other {
		t.Errorf("long name: %q, %q", long, other)
	}
}

func TestShownBedrock(t *testing.T) {
	setOption(t, "name_prefix", "_")
	for in, want := range map[string]string{"_mantishere": "mantishere", "Aleggs": "Aleggs", "_": "_", "_Some_Guy": "Some_Guy"} {
		if got := shownBedrock(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
