package bridge

import (
	"testing"

	"github.com/ezchr/delta/bedrockpack/anim"
	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/delta/bedrockpack/molang"
	"github.com/ezchr/go-mcjava/latest"

	"github.com/ezchr/go-mcjava/version"
)

// A layer's condition is read from the wearer's properties.
func TestLayerCondition(t *testing.T) {
	p := &Player{}
	e := &entity{props: map[string]any{"t:wings": int32(2)}, meta: map[uint32]any{}}
	st := &anim.State{}
	p.animInputs(e, &modelAnim{st: st}, 0)
	env := molang.NewEnv(st, 1)
	for src, want := range map[string]bool{
		"query.property('t:wings') == 2 && !context.is_first_person && !query.is_in_ui && !query.graphics_mode_is_any('simple', 'fancy')": true,
		"query.property('t:wings') == 3": false,
		"q.property('t:wings') > 0 && q.graphics_mode_is_any('simple', 'fancy')": false,
		"v.faction_outline": false,
	} {
		if got := layerCond(src).Eval(env) != 0; got != want {
			t.Errorf("%s: %v", src, got)
		}
	}
}

// A player with the property of a pack's player layer wears it, as a display riding the player
// (the Java client's own player here), until the property says otherwise.
func TestLayersShown(t *testing.T) {
	p, take := soundPlayer(t, version.Newest)
	p.rem.jpack = &javaPack{packBuild: &packBuild{sha: "x", res: &javapack.Result{PlayerLayers: []javapack.Layer{
		{When: "query.property('t:wings') == 2", Entity: javapack.Entity{Model: "delta:entity/x", Scale: 1}}}}}}
	p.world = newWorld(p.rem.pal, 0)
	count := func(out []outPacket, id int32) (n int) {
		for _, o := range out {
			if o.id == id {
				n++
			}
		}
		return n
	}
	ticks := func() []outPacket {
		for range layerTicks {
			p.layerTick()
		}
		return take()
	}
	p.selfWearer().props = map[string]any{"t:wings": int32(2)}
	out := ticks()
	if count(out, latest.ClientboundPlayAddEntity) != 1 || count(out, latest.ClientboundPlaySetPassengers) != 1 {
		t.Fatalf("not shown: %d packets, worn %v", len(out), p.packs.self.worn)
	}
	p.mv.yaw = 120
	if out = ticks(); count(out, latest.ClientboundPlayMoveEntityRot) == 0 {
		t.Fatal("did not turn with the player")
	}
	p.packs.self.props["t:wings"] = int32(0)
	if out = ticks(); count(out, latest.ClientboundPlayRemoveEntities) != 1 || len(p.packs.self.worn) != 0 {
		t.Fatalf("not taken off: worn %v", p.packs.self.worn)
	}
}
