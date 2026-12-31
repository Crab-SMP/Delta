package bridge

import (
	"image/color"
	"log/slog"
	"testing"

	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func fixPlayer(t *testing.T) (*Player, func() []outPacket) {
	p, take := hudPlayer()
	p.log = slog.New(slog.DiscardHandler)
	p.win = newWindows(p)
	p.rem = &Remote{}
	p.rem.gd.EntityRuntimeID = 7
	p.world = &World{}
	p.javaLoaded = true
	return p, take
}

// A text whose words change without its place (what setText sends) stays, on the same display.
func TestShapeText(t *testing.T) {
	p, take := fixPlayer(t)
	first := protocol.PrimitiveShape{NetworkID: 3, Type: protocol.Option[uint8](2), Location: protocol.Option(mgl32.Vec3{1, 2, 3}),
		Colour: protocol.Option(color.RGBA{255, 255, 255, 255}), ExtraShapeData: &protocol.TextShape{Text: "one"}}
	p.keepShape(&first)
	if n := count(take(), latest.ClientboundPlayAddEntity); n != 1 {
		t.Fatalf("%d displays", n)
	}
	p.keepShape(&protocol.PrimitiveShape{NetworkID: 3, Type: protocol.Option[uint8](2), ExtraShapeData: &protocol.TextShape{Text: "two"}})
	out := take()
	if count(out, latest.ClientboundPlayRemoveEntities) != 0 || count(out, latest.ClientboundPlayAddEntity) != 0 || count(out, latest.ClientboundPlaySetEntityData) != 1 {
		t.Error("a changed text was taken away or made anew")
	}
	p.keepShape(&protocol.PrimitiveShape{NetworkID: 3})
	if count(take(), latest.ClientboundPlayRemoveEntities) != 1 {
		t.Error("a removed text stays")
	}
}

// Wings show on the player who has them, ride them, and go when they are taken off.
func TestWorn(t *testing.T) {
	p, take := fixPlayer(t)
	res := &javapack.Result{Worn: []javapack.Look{
		{Cond: "query.property('crab:cosmetic_wings') == 2 && !context.is_first_person && !query.graphics_mode_is_any('simple', 'fancy')", Ent: javapack.Entity{Model: "delta:wings", Scale: 1}},
		{Cond: "query.property('crab:cosmetic_wings') == 3", Ent: javapack.Entity{Model: "delta:other", Scale: 1}}}}
	p.rem.jpack = &javaPack{packBuild: &packBuild{res: res}}
	p.ents.props = actorProps{rem: p.rem, types: map[string][]propDef{"minecraft:player": {{name: "crab:cosmetic_wings", kind: propInt}}}}
	set := func(rid uint64, v int32) {
		pk := &packet.SetActorData{EntityRuntimeID: rid, EntityProperties: protocol.EntityProperties{IntegerProperties: []protocol.IntegerEntityProperty{{Index: 0, Value: v}}}}
		for _, f := range bedrockHandlers[packet.IDSetActorData] {
			f(p, pk)
		}
		p.wornTick()
	}
	set(7, 2)
	if n := count(take(), latest.ClientboundPlayAddEntity); n != 0 {
		t.Fatalf("own wings are shown: %d models", n)
	}
	other := &entity{id: 40, rid: 9, bedrock: "minecraft:player", t: entityTypes["minecraft:player"], java: "minecraft:player", meta: protocol.EntityMetadata{}, spawned: true}
	p.ents.shown[9] = other
	set(9, 2)
	out := take()
	if count(out, latest.ClientboundPlayAddEntity) != 1 || count(out, latest.ClientboundPlaySetPassengers) == 0 {
		t.Fatalf("wings: %d models, %d rides", count(out, latest.ClientboundPlayAddEntity), count(out, latest.ClientboundPlaySetPassengers))
	}
	other.flags = 1 << protocol.EntityDataFlagSneaking
	p.wornTick()
	if out := take(); count(out, latest.ClientboundPlayAddEntity) != 0 || count(out, latest.ClientboundPlaySetEntityData) != 1 {
		t.Error("sneaking does not just move the wings")
	}
	set(9, 0)
	if count(take(), latest.ClientboundPlayRemoveEntities) != 1 {
		t.Error("wings stay after they are taken off")
	}
}

func TestTurnBody(t *testing.T) {
	body := 0.0
	for range 60 {
		body = turnBody(body, 90, 0, 0)
	}
	if body < 39 || body > 41 {
		t.Errorf("standing, head at 90: body %v", body)
	}
	for range 60 {
		body = turnBody(body, 0, 0, 0.2)
	}
	if body < -1 || body > 1 {
		t.Errorf("walking south: body %v", body)
	}
}
