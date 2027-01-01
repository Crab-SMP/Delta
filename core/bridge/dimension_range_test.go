package bridge

import (
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

func TestBedrockRangeFromDefinitions(t *testing.T) {
	defs := []protocol.DimensionDefinition{
		{Name: "a:lobby", DimensionType: 1004, MinimumY: 0, HeightRange: 256},
		{Name: "minecraft:nether", MinimumY: 0, HeightRange: 256},
	}
	for dim, want := range map[int32]cube.Range{
		0:    {-64, 319}, // not redefined
		1:    {0, 255},
		1004: {0, 255},
		1005: {-64, 319},
	} {
		if got := bedrockRange(dim, defs...); got != want {
			t.Errorf("dimension %d: %v, want %v", dim, got, want)
		}
	}
}
