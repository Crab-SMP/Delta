package bridge

import (
	"reflect"
	"testing"

	"delta/core/internal/bdsphys"
)

// The server's player has to meet every block as bdsphys knows it, whatever the client's is like.
func TestServerBlocks(t *testing.T) {
	p, _ := blockPlayer(t, floor("stone", 63))
	w := p.moves()
	for i := range w.pal.States {
		want, known := bdsphys.FromPalette(w.pal, uint32(i))
		if got := w.of(uint32(i)); known && !reflect.DeepEqual(got.Block.Block, want) {
			t.Fatalf("%s: %+v, want %+v", w.pal.States[i].Name, got.Block.Block, want)
		}
	}
}
