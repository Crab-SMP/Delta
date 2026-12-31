package javapack

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

func TestCrabRoundFour(t *testing.T) {
	if os.Getenv("CRAB_PACK") == "" {
		t.Skip("CRAB_PACK not set")
	}
	src, _ := ReadDir(os.Getenv("CRAB_PACK"))
	in := &Input{Packs: []*Source{src}, MaxParts: 24}
	for _, set := range []string{"crab", "nexus", "ocean", "magma", "phantom"} {
		for piece, slot := range map[string]string{"helmet": "slot.armor.head", "chestplate": "slot.armor.chest"} {
			in.Items = append(in.Items, Item{ID: "astral:" + set + "_" + piece, Data: map[string]any{"components": map[string]any{
				"minecraft:icon": map[string]any{"textures": map[string]any{"default": "astral:" + set + "_" + piece}}, "minecraft:wearable": map[string]any{"slot": slot}}}})
		}
	}
	res, err := Convert(in)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(os.Getenv("CRAB_OUT"), res.Zip, 0o644)
	for id, e := range res.ItemEquip {
		fmt.Println("equip", id, e, res.ItemModels[id])
	}
	for _, id := range []string{SkinWide, SkinSlim} {
		e := res.Entities[id]
		n := 0
		for _, p := range e.Anim.Parts {
			n += len(res.Skins[fmt.Sprintf("%s#%d", p.Model, p.Index)])
		}
		fmt.Println("skin", id, e.Model, "parts", len(e.Anim.Parts), "texels", n, "whole", len(res.Skins[e.Model]), "scale", e.Scale, e.Translation, "moves", e.Anim.Moves())
	}
	if n := len(res.Skins[res.Entities[SkinHead].Model]); n != 384 {
		t.Error("head texels", n)
	}
	j, _ := json.Marshal(res.Skins)
	_ = os.WriteFile(os.Getenv("CRAB_OUT")+".json", j, 0o644)
	in2 := 0
	for _, l := range res.Worn {
		if l.Inside {
			in2++
		}
	}
	fmt.Println("rims", in2, "standins", res.StandIns["astral:player_seat"], res.StandIns["astral:cosmetic_display"], "zip", len(res.Zip))
}
