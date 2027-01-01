package bridge

import (
	"testing"

	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// mountClient keeps the entities of a Java client the way the client does: one whose UUID is taken is refused,
// riders of an entity it does not have are ignored, and an entity that goes leaves its riders where they are.
type mountClient struct {
	t    *testing.T
	ids  map[int32]uuid.UUID
	used map[uuid.UUID]int32
	on   map[int32]int32
}

func newMountClient(t *testing.T) *mountClient {
	return &mountClient{t, map[int32]uuid.UUID{}, map[uuid.UUID]int32{}, map[int32]int32{}}
}

func (c *mountClient) remove(id int32) {
	delete(c.used, c.ids[id])
	delete(c.ids, id)
	delete(c.on, id)
	for rider, v := range c.on {
		if v == id {
			delete(c.on, rider)
		}
	}
}

func (c *mountClient) read(out []outPacket) {
	for _, pk := range out {
		r := wire.NewReader(pk.w.B)
		switch pk.id {
		case latest.ClientboundPlayAddEntity:
			id, u := r.VarInt(), uuid.UUID(r.UUID())
			if old, taken := c.used[u]; taken {
				c.t.Errorf("entity %d is refused: %d has its UUID", id, old)
				continue
			}
			c.remove(id)
			c.ids[id], c.used[u] = u, id
		case latest.ClientboundPlayRemoveEntities:
			for n := r.VarInt(); n > 0; n-- {
				c.remove(r.VarInt())
			}
		case latest.ClientboundPlaySetPassengers:
			v := r.VarInt()
			if _, ok := c.ids[v]; !ok {
				continue
			}
			for rider, on := range c.on {
				if on == v {
					delete(c.on, rider)
				}
			}
			for n := r.VarInt(); n > 0; n-- {
				if id := r.VarInt(); c.ids[id] != (uuid.UUID{}) {
					c.on[id] = v
				}
			}
		}
	}
}

// riding counts the worn models on a player; each one must be on the client and ride them.
func (c *mountClient) riding(p *Player, e *entity, want int) {
	c.t.Helper()
	w := p.worn.by[e.rid]
	if w == nil || len(w.on) != want {
		c.t.Fatalf("worn models: %+v, want %d", w, want)
	}
	for _, rid := range w.on {
		if id := p.ents.shown[rid].id; c.on[id] != e.id {
			c.t.Errorf("model %d stands by itself", id)
		}
	}
}

func TestWornStaysOn(t *testing.T) {
	p, take := fixPlayer(t)
	worn := []javapack.Look{}
	for _, m := range []string{"wings", "pet", "cape", "hat"} {
		worn = append(worn, javapack.Look{Cond: "query.property('crab:cosmetic_wings') == 2", Ent: javapack.Entity{Model: "delta:" + m, Scale: 1}})
	}
	res := &javapack.Result{Worn: worn, Entities: map[string]javapack.Entity{"crab:npc": {Model: "delta:npc", Scale: 1}}}
	p.rem.jpack = &javaPack{packBuild: &packBuild{res: res}}
	p.ents.props = actorProps{rem: p.rem, types: map[string][]propDef{"minecraft:player": {{name: "crab:cosmetic_wings", kind: propInt}}}}
	c := newMountClient(t)
	for i := range 4 {
		p.addModelActor(&packet.AddActor{EntityType: "crab:npc", EntityRuntimeID: uint64(100 + i), EntityUniqueID: int64(100 + i)})
	}
	dress := func(rid uint64) {
		pk := &packet.SetActorData{EntityRuntimeID: rid, EntityProperties: protocol.EntityProperties{IntegerProperties: []protocol.IntegerEntityProperty{{Index: 0, Value: 2}}}}
		for _, f := range bedrockHandlers[packet.IDSetActorData] {
			f(p, pk)
		}
		p.wornTick()
	}
	player := func(rid uint64, spawned bool) *entity {
		e := &entity{rid: rid, uniq: int64(rid), uuid: entityUUID(rid), bedrock: "minecraft:player", t: entityTypes["minecraft:player"], java: "minecraft:player", meta: protocol.EntityMetadata{}}
		p.trackEntity(e)
		if spawned {
			p.showEntity(e)
		}
		return e
	}

	a := player(9, true)
	dress(9)
	c.read(take())
	c.riding(p, a, 4)

	late := player(10, false) // its skin is still being looked up
	dress(10)
	p.showEntity(late)
	p.wornTick()
	c.read(take())
	c.riding(p, late, 4)

	a.dead = true
	p.revivePlayer(a)
	p.wornTick()
	c.read(take())
	c.riding(p, a, 4)

	p.removeEntity(9, false)
	p.wornTick()
	c.read(take())
	for id := range c.ids {
		if e := p.ents.byJava[id]; e == nil {
			t.Errorf("entity %d stays on the client", id)
		}
	}
}
