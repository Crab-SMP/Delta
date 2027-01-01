package bridge

import (
	"testing"

	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func TestShulkerContents(t *testing.T) {
	p, _ := movePlayer(t)
	p.win = newWindows(p)
	for i, n := range []string{"minecraft:undyed_shulker_box", "minecraft:diamond", "minecraft:iron_sword", "astral:thing"} {
		p.rem.gd.Items = append(p.rem.gd.Items, protocol.ItemEntry{Name: n, RuntimeID: int16(50 + i)})
	}
	row := func(slot uint8, name string, n uint8, tag map[string]any) map[string]any {
		m := map[string]any{"Slot": slot, "Name": name, "Count": n, "Damage": int16(0)}
		if tag != nil {
			m["tag"] = tag
		}
		return m
	}
	box := protocol.ItemStack{Count: 1, ItemType: protocol.ItemType{NetworkID: 50}, NBTData: map[string]any{"Items": []any{
		row(0, "minecraft:diamond", 64, nil),
		row(4, "minecraft:iron_sword", 1, map[string]any{"ench": []any{map[string]any{"id": int16(9), "lvl": int16(5)}}, "display": map[string]any{"Name": "§cEdge"}}),
		row(26, "astral:thing", 3, nil), row(9, "gone:item", 2, nil), row(200, "minecraft:diamond", 1, nil), row(3, "", 0, nil)}}}
	var js jitem.Stack
	p.javaStack(box, &js)
	in, ok := js.Container()
	if !ok || len(in) != 27 {
		t.Fatalf("container %v with %d slots", ok, len(in))
	}
	diamond, _ := jitem.ByName("minecraft:diamond")
	if in[0].ID != diamond || in[0].Count != 64 || !in[1].Empty() || in[4].CustomName.Text == "" || len(in[4].Enchantments) != 1 || in[26].Count != 3 || in[9].ItemName.Text != "Item" {
		t.Errorf("contents %+v", in)
	}
	var w wire.Writer
	p.writeStack(&w, box)
	r := wire.NewReader(w.B)
	var back jitem.Stack
	back.Decode(r)
	if got, ok := back.Container(); r.Err != nil || len(r.B) != 0 && r.Len() != 0 || !ok || len(got) != 27 {
		t.Errorf("read back: %v, %v, %d", r.Err, ok, len(got))
	}
	p.javaStack(protocol.ItemStack{Count: 1, ItemType: protocol.ItemType{NetworkID: 50}}, &js)
	if _, ok := js.Container(); ok {
		t.Error("an empty box has contents")
	}
}

func TestSpectator(t *testing.T) {
	p, _ := movePlayer(t)
	p.java.out = nil
	p.setGameType(6)
	var mode, abilities int32 = -1, -1
	for _, o := range p.java.out {
		r := wire.NewReader(o.w.B)
		switch o.id {
		case latest.ClientboundPlayPlayerInfoUpdate:
			if r.Byte() == tabMode && r.VarInt() == 1 && r.UUID() == p.profile.UUID {
				mode = r.VarInt()
			}
		case latest.ClientboundPlayPlayerAbilities:
			abilities = int32(r.Byte())
		}
	}
	if mode != GameSpectator || abilities != 7 {
		t.Errorf("own row says mode %d, abilities %d", mode, abilities)
	}
	// The server's abilities do not say in the base layer that a spectator flies.
	p.dispatchBedrock(&packet.UpdateAbilities{AbilityData: protocol.AbilityData{EntityUniqueID: p.rem.gd.EntityUniqueID,
		Layers: []protocol.AbilityLayer{{Type: protocol.AbilityLayerTypeBase}}}})
	if !p.self.flying || !p.self.mayFly {
		t.Error("the spectator fell out of the air")
	}
	// Another spectator is invisible, and seen again after.
	e := &entity{id: 90, rid: 30, uniq: 31, uuid: uuid.New(), t: entityTypes["minecraft:player"], meta: protocol.EntityMetadata{}}
	p.ents.shown[30], p.ents.byUnique[31], p.ents.byJava[90] = e, 30, e
	p.dispatchBedrock(&packet.UpdatePlayerGameType{GameType: 6, PlayerUniqueID: 31})
	if !e.flag(protocol.EntityDataFlagInvisible) {
		t.Error("another spectator can be seen")
	}
	p.dispatchBedrock(&packet.UpdatePlayerGameType{GameType: 0, PlayerUniqueID: 31})
	if e.flag(protocol.EntityDataFlagInvisible) {
		t.Error("it stays invisible")
	}
	javaIn(t, p, latest.ServerboundPlaySpectatorAction, func(w *wire.Writer) { w.VarInt(0) })
	if p.watches != 0 {
		t.Error("looks through nothing")
	}
	javaIn(t, p, latest.ServerboundPlaySpectatorAction, func(w *wire.Writer) { w.VarInt(91) })
	if p.watches != 90 {
		t.Errorf("looks through %d", p.watches)
	}
	javaIn(t, p, latest.ServerboundPlayPlayerInput, func(w *wire.Writer) { w.Byte(keyShift) })
	if p.watches != 0 {
		t.Error("sneaking does not end it")
	}
	p.setGameType(0)
	if p.self.flying || p.self.mayFly {
		t.Error("still flies in survival")
	}
}
