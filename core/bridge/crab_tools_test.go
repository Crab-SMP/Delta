package bridge

import (
	"testing"

	"delta/core/internal/blocks"

	"github.com/ezchr/go-mcjava/latest"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

func TestCustomTools(t *testing.T) {
	setOption(t, "attack_cooldown", "java")
	p, _ := blockPlayer(t, floor("stone", 63))
	speeds := func(speed ...float64) map[string]any {
		var l []any
		for _, s := range speed {
			l = append(l, map[string]any{"block": map[string]any{"name": "minecraft:stone"}, "speed": float32(s)})
		}
		return map[string]any{"components": map[string]any{"minecraft:digger": map[string]any{"destroy_speeds": l},
			"minecraft:tags": map[string]any{"tags": []any{"bf:cooldown_25"}}}}
	}
	p.items().add([]protocol.ItemEntry{
		{Name: "bf:diamond_axe", RuntimeID: 9001, ComponentBased: true, Data: speeds(6, 6, 12)},
		{Name: "astral:nexus_pickaxe", RuntimeID: 9002, ComponentBased: true, Data: speeds(9)},
		{Name: "astral:odd_thing", RuntimeID: 9003, ComponentBased: true, Data: speeds()},
		{Name: "bf:netherite_sword", RuntimeID: 9004, ComponentBased: true, Data: speeds(15)},
	})
	st := func(id int32) protocol.ItemStack {
		return protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: id}, Count: 1}
	}
	for _, c := range []struct {
		id          int32
		kind, level int
		dig, attack float64
	}{{9001, blocks.ToolAxe, 4, 6, 1}, {9002, blocks.ToolPickaxe, 4, 9, 1.2}, {9003, -1, 0, 1, 0.8}, {9004, blocks.ToolSword, 4, 15, 1.6}, {0, -1, 0, 1, 4}} {
		kind, level, dig := p.toolIn(st(c.id))
		if kind != c.kind || level != c.level || dig != c.dig {
			t.Errorf("%d: tool %d level %d speed %v, want %+v", c.id, kind, level, dig, c)
		}
		if got := p.weaponSpeed(st(c.id)); got != c.attack {
			t.Errorf("%d: attack speed %v, want %v", c.id, got, c.attack)
		}
	}
}

func TestInventoryAfterRespawn(t *testing.T) {
	p, take := fixPlayer(t)
	p.win.held = 4
	take()
	p.sendRespawn("minecraft:the_nether", GameSurvival, 3)
	if !p.win.dirty || count(take(), latest.ClientboundPlaySetHeldSlot) != 1 {
		t.Error("the inventory is not sent again after a respawn")
	}
}

func TestSoftBlocks(t *testing.T) {
	p, _ := blockPlayer(t, map[[3]int]string{{1, 64, 1}: "short_grass", {2, 64, 1}: "stone"})
	if !p.softBlock(protocol.BlockPos{1, 64, 1}) || p.softBlock(protocol.BlockPos{2, 64, 1}) {
		t.Error("grass wears a tool, or stone does not")
	}
}
