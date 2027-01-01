package bridge

import (
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func sentIDs(p *Player, id int32) (out [][]byte) {
	for _, o := range p.java.out {
		if o.id == id {
			out = append(out, o.w.B)
		}
	}
	return out
}

// TestDigRefused: a block the client took away comes back at once when the server refuses it, when it never breaks on
// Bedrock, and after a while when nothing is heard.
func TestDigRefused(t *testing.T) {
	p, take := movePlayer(t)
	p.win = newWindows(p)
	set := func(pos protocol.BlockPos, name string) uint32 {
		t.Helper()
		rid := uint32(rid(t, p, name))
		at := ChunkPos{pos[0] >> 4, pos[2] >> 4}
		if p.world.cols[at] == nil {
			p.world.cols[at] = &column{c: chunk.New(p.world.reg, p.world.r), sent: true}
		}
		p.dispatchBedrock(&packet.UpdateBlock{Position: pos, NewBlockRuntimeID: rid})
		return rid
	}
	dig := func(raw int32, pos protocol.BlockPos, seq int32) {
		javaIn(t, p, latest.ServerboundPlayPlayerAction, func(w *wire.Writer) {
			w.VarInt(raw)
			w.Position(int(pos[0]), int(pos[1]), int(pos[2]))
			w.Byte(1)
			w.VarInt(seq)
		})
	}
	acked := func() bool {
		p.java.out = nil
		for _, f := range tickHooks {
			f(p)
		}
		return len(sentIDs(p, latest.ClientboundPlayBlockChangedAck)) > 0
	}
	a := &p.win.act

	// Bedrock is slower than the client, and refuses in the end.
	pos := protocol.BlockPos{1, 63, 1}
	rid := set(pos, "minecraft:stone")
	dig(0, pos, 1)
	dig(3, pos, 2)
	if !a.javaDone || acked() {
		t.Error("the client does not wait for the Bedrock progress")
	}
	p.dispatchBedrock(&packet.UpdateBlock{Position: pos, NewBlockRuntimeID: rid})
	if !acked() {
		t.Error("a refused block stays away")
	}
	// Nothing is ever heard.
	dig(0, pos, 3)
	dig(3, pos, 4)
	a.ackAt = time.Now().Add(-time.Second)
	a.doneAt = time.Now().Add(-2 * doneHold)
	if !acked() {
		t.Error("the client waits for ever")
	}
	// A block that never breaks on Bedrock.
	a.breaking, a.javaDone = false, false
	hard := protocol.BlockPos{2, 63, 1}
	set(hard, "minecraft:bedrock")
	dig(0, hard, 5)
	dig(3, hard, 6)
	if a.breaking || !acked() {
		t.Error("a block that never breaks blocks the others")
	}
	// Where nothing may be broken the client digs at speed 0 and the server hears no breaking.
	p.java.out = nil
	if !p.crabTitle(nil, digMark+"0") || len(sentIDs(p, latest.ClientboundPlayUpdateAttributes)) != 1 {
		t.Error("the client is not told")
	}
	p.crabTitle(nil, digMark+"0")
	if len(sentIDs(p, latest.ClientboundPlayUpdateAttributes)) != 1 {
		t.Error("told twice")
	}
	take()
	a.blockActions = nil
	dig(0, pos, 7)
	if a.breaking || len(a.blockActions) != 2 || a.blockActions[1].Action != protocol.PlayerActionAbortBreak {
		t.Errorf("breaks at spawn: %+v", a.blockActions)
	}
	p.crabTitle(nil, digMark+"1")
	dig(0, pos, 8)
	if !a.breaking {
		t.Error("breaks nothing any more")
	}
}

func TestBars(t *testing.T) {
	p, _ := movePlayer(t)
	kinds := func(title string) (out []int32) {
		p.java.out = nil
		if !p.crabTitle(nil, title) {
			t.Errorf("%q is shown as a title", title)
		}
		for _, b := range sentIDs(p, latest.ClientboundPlayBossEvent) {
			r := wire.NewReader(b)
			r.UUID()
			out = append(out, r.VarInt())
		}
		return out
	}
	eq := func(got []int32, want ...int32) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("sent %v, want %v", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("sent %v, want %v", got, want)
			}
		}
	}
	eq(kinds(barMark + `{"i":"skill","t":""}`))
	eq(kinds(barMark+`{"i":"skill","t":"§bMining §7Lv §f3","p":0.25,"c":"green"}`), 0)
	eq(kinds(barMark+`{"i":"skill","t":"§bMining §7Lv §f3","p":0.5,"c":"green"}`), 2)
	eq(kinds(barMark+`{"i":"parkour","t":"Parkour","p":1,"c":"blue"}`), 0)
	eq(kinds(barMark+`{"i":"skill","t":""}`), 1)
	eq(kinds(barMark + `{"i":"skill","t":""}`))
}

// TestFarJump: what a player wears is made again where it was put, not left behind.
func TestFarJump(t *testing.T) {
	p, take := fixPlayer(t)
	res := &javapack.Result{Worn: []javapack.Look{{Cond: "query.property('crab:cosmetic_wings') == 2", Ent: javapack.Entity{Model: "delta:wings", Scale: 1}}}}
	p.rem.jpack = &javaPack{packBuild: &packBuild{res: res}}
	p.ents.props = actorProps{rem: p.rem, types: map[string][]propDef{"minecraft:player": {{name: "crab:cosmetic_wings", kind: propInt}}}}
	e := &entity{rid: 9, uniq: 9, uuid: entityUUID(9), bedrock: "minecraft:player", t: entityTypes["minecraft:player"], java: "minecraft:player", meta: protocol.EntityMetadata{}}
	p.trackEntity(e)
	p.showEntity(e)
	pk := &packet.SetActorData{EntityRuntimeID: 9, EntityProperties: protocol.EntityProperties{IntegerProperties: []protocol.IntegerEntityProperty{{Index: 0, Value: 2}}}}
	for _, f := range bedrockHandlers[packet.IDSetActorData] {
		f(p, pk)
	}
	p.wornTick()
	c := newMountClient(t)
	c.read(take())
	c.riding(p, e, 1)
	old := int32(0)
	for id := range c.on {
		old = id
	}
	p.moveEntity(e, mgl64.Vec3{3, 0, 0}, 0, 0, 0, true, false)
	p.wornTick()
	c.read(take())
	if _, ok := c.ids[old]; !ok {
		t.Error("a short walk makes the cosmetics again")
	}
	p.moveEntity(e, mgl64.Vec3{900, 70, 0}, 0, 0, 0, true, true)
	c.read(take())
	if _, ok := c.ids[old]; ok {
		t.Error("the cosmetics stay where the player was")
	}
	p.wornTick()
	out := take()
	for _, o := range out {
		if o.id == latest.ClientboundPlayAddEntity {
			r := wire.NewReader(o.w.B)
			r.VarInt()
			r.UUID()
			r.VarInt()
			if x := r.Float64(); x != 900 {
				t.Errorf("made again at %v", x)
			}
		}
	}
	c.read(out)
	c.riding(p, e, 1)
}

// TestBossName: one name over the box, none at the feet, and it follows the health.
func TestBossName(t *testing.T) {
	p, take := fixPlayer(t)
	res := &javapack.Result{Entities: map[string]javapack.Entity{"astral:boss": {Model: "delta:boss", Scale: 1}}}
	p.rem.jpack = &javaPack{packBuild: &packBuild{res: res}}
	meta := func(name string) protocol.EntityMetadata {
		return protocol.EntityMetadata{protocol.EntityDataKeyName: name, protocol.EntityDataKeyAlwaysShowNameTag: uint8(1), protocol.EntityDataKeyWidth: float32(2.4), protocol.EntityDataKeyHeight: float32(4.4)}
	}
	p.dispatchBedrock(&packet.AddActor{EntityType: "astral:boss", EntityRuntimeID: 70, EntityUniqueID: 70, EntityMetadata: meta("§6Boss 2500/2500")})
	e, me := p.ents.shown[70], p.packs.ents[70]
	if e == nil || me == nil {
		t.Fatal("no boss")
	}
	var w wire.Writer
	var tab dataTable
	p.writeEntityData(dataWriter{&w, &tab, p.ver(), p.sentType(e.id)}, e)
	visible := false
	index, _, _ := lookupField(p.ver(), p.sentType(e.id), edCustomNameVisible)
	for i := range tab.n {
		if tab.index[i] == index {
			visible = w.B[tab.start[i]+2] == 1
		}
	}
	if visible {
		t.Error("a second name at its feet")
	}
	for range aimNameTicks {
		p.modelFxTick()
	}
	if me.nameTag == 0 || me.nameText != "§6Boss 2500/2500" {
		t.Errorf("name %q", me.nameText)
	}
	take()
	p.dispatchBedrock(&packet.SetActorData{EntityRuntimeID: 70, EntityMetadata: meta("§cIt falls\n§6Boss 900/2500")})
	for range aimNameTicks {
		p.modelFxTick()
	}
	if me.nameText != "§cIt falls\n§6Boss 900/2500" {
		t.Errorf("name %q", me.nameText)
	}
}
