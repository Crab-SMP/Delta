package bridge

import (
	"encoding/json"
	"log/slog"
	"testing"

	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func TestChestMenu(t *testing.T) {
	p, take := hudPlayer()
	p.log = slog.New(slog.DiscardHandler)
	p.win = newWindows(p)
	title := chestMark + `{"t":"§fShop","r":3,"p":1,"i":[
		{"s":4,"n":"§aBuy","l":["§7Cheap"],"i":"java:diamond_sword","a":"b","x":2},
		{"s":5,"g":[2],"n":"Hidden","a":"b","x":3},
		{"s":8,"n":"Next","a":"p","x":2}]}`
	data, _ := json.Marshal(map[string]any{"type": "form", "title": title, "content": "", "buttons": []any{}})
	p.showForm(&packet.ModalFormRequest{FormID: 7, FormData: data})
	out := take()
	if count(out, latest.ClientboundPlayOpenScreen) != 1 || count(out, latest.ClientboundPlayShowDialog) != 0 {
		t.Fatal("no chest was opened")
	}
	first := func(out []outPacket, slot int) jitem.Stack {
		for i := len(out) - 1; i >= 0; i-- {
			if out[i].id != latest.ClientboundPlayContainerSetContent {
				continue
			}
			r := wire.NewReader(out[i].w.B)
			r.VarInt()
			r.VarInt()
			n := int(r.VarInt())
			if n != 27+36 {
				t.Fatalf("%d slots", n)
			}
			for k := range n {
				var s jitem.Stack
				s.DecodeFor(r, p.win.proto())
				if r.Err != nil {
					t.Fatalf("slot %d: %v", k, r.Err)
				}
				if k == slot {
					return s
				}
			}
		}
		t.Fatal("no content")
		return jitem.Stack{}
	}
	if s := first(out, 4); s.ID != mustJavaItem("minecraft:diamond_sword") || len(s.Lore) != 1 {
		t.Errorf("slot 4: %+v", s)
	}
	if s := first(out, 5); !s.Empty() {
		t.Error("an item of page 2 is on page 1")
	}
	p.clickChest(8, 0, 0)
	if s := first(take(), 5); s.Empty() {
		t.Error("page 2 does not show its item")
	}
	p.clickChest(4, 0, 0)
	if p.chest.open || p.chest.linger == 0 {
		t.Error("the button did not answer the form")
	}
}

func TestToolBase(t *testing.T) {
	for in, want := range map[string]string{"bf:diamond_sword": "diamond_sword", "bf:mace_enchanted": "mace",
		"astral:nexus_pickaxe": "netherite_pickaxe", "bf:golden_axe": "golden_axe", "astral:crab_key": "", "astral:taxes": ""} {
		if got := toolBase(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
