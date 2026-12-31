package bridge

import (
	"os"
	"testing"

	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func testSkin(id, geometry string) protocol.Skin {
	d := make([]byte, 64*64*4)
	for i := range d {
		d[i] = 255
	}
	return protocol.Skin{SkinID: id, SkinImageWidth: 64, SkinImageHeight: 64, SkinData: d, SkinResourcePatch: []byte(`{"geometry":{"default":"` + geometry + `"}}`)}
}

// A statue, a placed head and an emote, with the server's own pack (CRAB_PACK).
func TestFigures(t *testing.T) {
	dir := os.Getenv("CRAB_PACK")
	if dir == "" {
		t.Skip("CRAB_PACK not set")
	}
	src, _ := javapack.ReadDir(dir)
	res, err := javapack.Convert(&javapack.Input{Packs: []*javapack.Source{src}, MaxParts: 24})
	if err != nil {
		t.Fatal(err)
	}
	p, take := fixPlayer(t)
	p.world = nil
	p.rem.jpack = &javaPack{packBuild: &packBuild{res: res}}
	for i, geo := range []string{"geometry.crab.figure", "geometry.crab.player_head"} {
		id := uuid.New()
		p.playerList(&packet.PlayerList{Entries: []protocol.PlayerListEntry{{ActionType: protocol.PlayerListActionAdd, UUID: id, Username: "statue", Skin: testSkin("s", geo)}}})
		p.addPlayer(&packet.AddPlayer{UUID: id, EntityRuntimeID: uint64(100 + i)})
		out := take()
		if count(out, latest.ClientboundPlayAddEntity) != 1 || count(out, latest.ClientboundPlayPlayerInfoUpdate) != 0 {
			t.Errorf("%s: %d entities, %d tab entries", geo, count(out, latest.ClientboundPlayAddEntity), count(out, latest.ClientboundPlayPlayerInfoUpdate))
		}
		big := 0
		for _, o := range out {
			if o.id == latest.ClientboundPlaySetEntityData {
				big = max(big, len(o.w.B))
			}
		}
		if want := []int{1632 * 4, 384 * 4}[i]; big < want {
			t.Errorf("%s: %d bytes of colours, want %d", geo, big, want)
		}
	}
	id := uuid.New()
	p.figs.skins = map[uuid.UUID]figureSkin{id: {model: javapack.SkinSlim, pix: &skinPixels{}}}
	pl := &entity{id: 40, rid: 9, bedrock: "minecraft:player", t: entityTypes["minecraft:player"], java: "minecraft:player", meta: protocol.EntityMetadata{}, spawned: true, bedrockID: id,
		props: map[string]any{"crab:emote_slot": int32(1)}}
	p.ents.shown[9] = pl
	play := func(name, stop string) {
		for _, f := range bedrockHandlers[packet.IDAnimateEntity] {
			f(p, &packet.AnimateEntity{Animation: name, StopCondition: stop, EntityRuntimeIDs: []uint64{9}})
		}
	}
	play("animation.not.there", "")
	if pl.emoting != 0 {
		t.Fatal("an animation nobody has hides the player")
	}
	name := os.Getenv("CRAB_EMOTE")
	play(name, "q.property('crab:emote_slot') != 1")
	if pl.emoting == 0 {
		t.Fatal("the emote does not play")
	}
	take()
	moved := 0
	for range 40 {
		p.animTick()
		p.emoteTick()
		moved += count(take(), latest.ClientboundPlaySetEntityData)
	}
	em := p.figs.emotes[9]
	if em == nil || len(p.packs.ents[em.rid].anim.parts) != 6 || moved < 20 {
		t.Fatalf("emote %v moved %d times", em, moved)
	}
	pl.props["crab:emote_slot"] = int32(2)
	for range 20 {
		p.animTick()
		p.emoteTick()
	}
	if pl.emoting != 0 || len(p.figs.emotes) != 0 {
		t.Error("the emote does not end")
	}
}

func TestGlow(t *testing.T) {
	e := &entity{props: map[string]any{"crab:glow": int32(14)}}
	seen := map[int32]bool{}
	for beat := range uint64(40) {
		c, sight := glowOf(e, beat)
		if c < 0 || !sight {
			t.Fatal("no colour")
		}
		seen[c] = true
	}
	if len(seen) != 7 {
		t.Errorf("the rainbow has %d colours", len(seen))
	}
	e.props = map[string]any{"crab:outline": int32(1), "crab:glow": int32(3)}
	if c, sight := glowOf(e, 0); c != 12 || sight {
		t.Errorf("a mate's outline: colour %d, sight %v", c, sight)
	}
}

func TestTab(t *testing.T) {
	p, take := fixPlayer(t)
	id := uuid.New()
	p.ents.tab[id] = &tabEntry{id: id, name: "Aleggs", bedrock: "Aleggs", sent: true}
	show := func(text string) (rows, heads int) {
		if !p.crabTabList(tabMark + `{"h":["","{shine}CrabSMP"],"f":["§aHi"],"n":[{"name":"Aleggs","text":"` + text + `","order":3}]}`) {
			t.Fatal("not taken")
		}
		out := take()
		return count(out, latest.ClientboundPlayPlayerInfoUpdate), count(out, latest.ClientboundPlayTabList)
	}
	if r, h := show("§fAleggs"); r != 1 || h != 1 {
		t.Errorf("%d rows, %d heads", r, h)
	}
	if r, _ := show("§fAleggs"); r != 0 {
		t.Error("the same row again")
	}
	if r, _ := show("§cAleggs"); r != 1 {
		t.Error("a changed row is not sent")
	}
	for range 40 {
		p.tabTick()
	}
	if n := count(take(), latest.ClientboundPlayTabList); n != 10 {
		t.Errorf("the light moved %d times in 2 seconds", n)
	}
}
