package bridge

import (
	"log/slog"
	"testing"

	"github.com/ezchr/go-mcjava/version"
	"github.com/go-gl/mathgl/mgl64"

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

// A server that puts a living player somewhere (a Respawn while joining) does not make the Java
// client load again: waiting for another player_loaded held the join for half a minute.
func TestRespawnAliveKeepsLoaded(t *testing.T) {
	p, _ := soundPlayer(t, version.Newest)
	p.rem.log = cfg.Log
	p.world = newWorld(p.rem.pal, 0)
	p.javaLoaded = true
	p.respawned(mgl64.Vec3{1, 64, 1}, false)
	if !p.javaLoaded {
		t.Fatal("javaLoaded dropped")
	}
}

// A vehicle the server removes without an unlink (a chair) is got off.
func TestRemovedVehicleIsLeft(t *testing.T) {
	p, _ := soundPlayer(t, version.Newest)
	p.rem.log = cfg.Log
	e := &entity{rid: 7, uniq: -7, bedrock: "t:seat", java: "minecraft:armor_stand", t: entityTypes["minecraft:armor_stand"], meta: map[uint32]any{}}
	if !p.trackEntity(e) {
		t.Fatal("not tracked")
	}
	p.ents.ride = rideState{uniq: -7, rid: 7}
	p.removeEntity(7, false)
	if p.ents.ride.uniq != 0 {
		t.Fatal("still riding")
	}
}
