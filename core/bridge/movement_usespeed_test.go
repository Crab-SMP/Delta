package bridge

import (
	"testing"

	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// An item's stack tells the Java client to slow as the server slows its player for it.
func TestUseEffects(t *testing.T) {
	p, _ := movePlayer(t)
	p.win = newWindows(p)
	uses := func(m map[string]any) map[string]any {
		return map[string]any{"components": map[string]any{"minecraft:use_modifiers": m}}
	}
	p.rem.gd.Items = []protocol.ItemEntry{
		{Name: "minecraft:apple", RuntimeID: 1},
		{Name: "minecraft:iron_spear", RuntimeID: 2, Data: uses(map[string]any{"movement_modifier": float32(1)})},
		{Name: "x:slow_horn", RuntimeID: 3, ComponentBased: true, Data: uses(map[string]any{"movement_modifier": float32(0.5)})},
		{Name: "x:free_horn", RuntimeID: 4, ComponentBased: true, Data: uses(map[string]any{})},
		{Name: "minecraft:stick", RuntimeID: 5},
	}
	for _, c := range []struct {
		id     int32
		name   string
		has    bool
		sprint bool
		speed  float32
	}{{1, "minecraft:apple", true, false, 0.1225}, {2, "minecraft:iron_spear", true, true, 1}, {3, "x:slow_horn", true, false, 0.25},
		{4, "x:free_horn", true, true, 1}, {5, "minecraft:stick", false, false, 0}} {
		var js jitem.Stack
		p.javaStack(protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: c.id}, Count: 1}, &js)
		data, ok := js.RawData(jitem.CompUseEffects)
		if ok != c.has {
			t.Errorf("%s: use_effects %v", c.name, ok)
		}
		if !ok {
			continue
		}
		r := wire.NewReader(data)
		sprint, _, speed := r.Bool(), r.Bool(), r.Float32()
		if sprint != c.sprint || speed-c.speed > 1e-6 || c.speed-speed > 1e-6 || float32(p.javaUseSpeed(c.name)) != speed {
			t.Errorf("%s: sprint %v, speed %v", c.name, sprint, speed)
		}
		if k := p.useModifier(c.name); k*k-speed > 1e-6 || speed-k*k > 1e-6 {
			t.Errorf("%s: the server slows by %v, the client by %v", c.name, k*k, speed)
		}
		// The client can read it.
		var w wire.Writer
		js.EncodeFor(&w, jitem.For(p.ver()))
		var back jitem.Stack
		br := wire.NewReader(w.B)
		back.DecodeFor(br, jitem.For(p.ver()))
		if br.Err != nil || br.Len() != 0 {
			t.Errorf("%s: read back %v", c.name, br.Err)
		}
	}
}
