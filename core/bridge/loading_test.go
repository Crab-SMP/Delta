package bridge

import (
	"log/slog"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The loading screen ends only once the chunks the server offered were asked for and came.
func TestLoadingWaitsForTerrain(t *testing.T) {
	p := &Player{log: slog.Default()}
	p.rem = &Remote{p: p, load: loading{on: true, min: 2}}
	p.world = &World{cols: map[ChunkPos]*column{}, pending: map[ChunkPos]*pendingColumn{}}
	p.javaLoaded = true
	tick := func(n int) {
		for range n {
			p.loadingTick()
		}
	}
	tick(5)
	if !p.rem.load.on {
		t.Fatal("over with no chunk")
	}
	p.world.cols[ChunkPos{}] = &column{}
	p.world.wants = []subWant{{}}
	tick(1)
	if !p.rem.load.on {
		t.Fatal("over with chunks still to ask for")
	}
	p.world.wants = nil
	p.world.pending[ChunkPos{1, 0}] = &pendingColumn{}
	tick(1)
	if !p.rem.load.on {
		t.Fatal("over with chunks still to come")
	}
	delete(p.world.pending, ChunkPos{1, 0})
	tick(1)
	if p.rem.load.on {
		t.Fatal("not over with the terrain here")
	}
	var inputs int
	for _, pk := range p.rem.testOut {
		if _, ok := pk.(*packet.PlayerAuthInput); ok {
			inputs++
		}
	}
	if inputs != 8 {
		t.Fatalf("%d inputs for 8 ticks", inputs)
	}
}
