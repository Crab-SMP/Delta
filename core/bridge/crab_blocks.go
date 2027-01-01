package bridge

import (
	"fmt"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/ezchr/delta/bedrockpack/javapack"
	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/latest"

	"delta/core/internal/blocks"
)

// Custom blocks that are smaller than their cell (javapack/crab_placed.go): an empty block and an item display in it for
// each one. The displays are no actors of the server's, so they are kept here by their place.

const (
	blockRID   = uint64(1)<<60 | ownRID
	placedMost = 2000 // displays a client gets at most
)

type placedLook struct {
	model string
	yaw   float32
}

type placedBlock struct {
	rid uint64
	id  int32
	idx uint32 // the block's index in the palette
}

// placedLooks gives the palette's states of such blocks their Java state, and says how each is drawn.
func placedLooks(pal *blocks.Palette, res *javapack.Result, hollow uint32) map[uint32]placedLook {
	out := map[uint32]placedLook{}
	for name, pl := range res.Placed {
		pal.EachCustom(name, func(i uint32, props map[string]any) {
			l := placedLook{pl.Model, 180}
			for _, r := range pl.Rules {
				holds := true
				for k, v := range r.When {
					if fmt.Sprint(props[k]) != v {
						holds = false
						break
					}
				}
				if !holds {
					continue
				}
				if r.Model != "" {
					l.model = r.Model
				}
				if r.Turn >= 0 {
					// A turn goes to the left, a yaw to the right, and a display shows its item from behind.
					l.yaw = float32(180 - 90*r.Turn)
				}
			}
			out[i] = l
			pal.SetHollow(i, hollow, pl.Dim)
		})
	}
	return out
}

func (p *Player) placedLook(idx uint32) (placedLook, bool) {
	if p.rem == nil || p.rem.placed == nil {
		return placedLook{}, false
	}
	l, ok := p.rem.placed[idx]
	return l, ok
}

func (p *Player) unplace(pos cube.Pos, b placedBlock) {
	w := p.pk()
	w.VarInt(1)
	w.VarInt(b.id)
	p.send(latest.ClientboundPlayRemoveEntities, w)
	delete(p.ents.byRuntime, b.rid)
	delete(p.small, pos)
}

// placeBlock shows what stands at a place now: a display, another one than before, or none.
func (p *Player) placeBlock(pos cube.Pos, idx uint32) {
	l, want := p.placedLook(idx)
	if have, ok := p.small[pos]; ok {
		if want && have.idx == idx {
			return
		}
		p.unplace(pos, have)
	}
	if !want || len(p.small) >= placedMost {
		return
	}
	typ := p.ver().BuiltinID("minecraft:entity_type", "minecraft:item_display")
	if typ < 0 {
		return
	}
	p.placedSeq++
	rid := blockRID | p.placedSeq
	id := p.ents.JavaID(rid)
	if p.small == nil {
		p.small = map[cube.Pos]placedBlock{}
	}
	p.small[pos] = placedBlock{rid, id, idx}
	w := p.pk()
	w.VarInt(id)
	w.UUID(entityUUID(rid))
	w.VarInt(typ)
	w.Float64(float64(pos[0]) + 0.5)
	w.Float64(float64(pos[1]) + 0.5)
	w.Float64(float64(pos[2]) + 0.5)
	w.LpVec3(0, 0, 0)
	w.Angle(0)
	w.Angle(l.yaw)
	w.Angle(l.yaw)
	w.VarInt(0)
	p.send(latest.ClientboundPlayAddEntity, w)

	w = p.pk()
	w.VarInt(id)
	p.dataHead(w, edItemDisplayItem)
	var js jitem.Stack
	js.Reset()
	js.ID, js.Count, js.ItemModel = javaPaper, 1, l.model
	js.Add(jitem.CompItemModel)
	js.EncodeFor(w, p.win.proto())
	w.Byte(0xff)
	p.send(latest.ClientboundPlaySetEntityData, w)
}

// placeColumn shows the blocks of a column that was sent.
func (p *Player) placeColumn(at ChunkPos, col *column) {
	if p.rem == nil || len(p.rem.placed) == 0 {
		return
	}
	low := col.c.Range()[0]
	for i, sub := range col.c.Sub() {
		layers := sub.Layers()
		if len(layers) == 0 {
			continue
		}
		pal, any := layers[0].Palette(), false
		for k := 0; k < pal.Len() && !any; k++ {
			_, any = p.rem.placed[pal.Value(uint16(k))]
		}
		if !any {
			continue
		}
		for n := range 4096 {
			x, y, z := n&15, n>>8, n>>4&15
			idx := layers[0].At(byte(x), byte(y), byte(z))
			if _, ok := p.rem.placed[idx]; ok {
				p.placeBlock(cube.Pos{int(at[0])<<4 + x, low + i<<4 + y, int(at[1])<<4 + z}, idx)
			}
		}
	}
}

func init() {
	chunkSentHooks = append(chunkSentHooks, func(p *Player, pos ChunkPos, col *column) { p.placeColumn(pos, col) })
	chunkForgetHooks = append(chunkForgetHooks, func(p *Player, at ChunkPos) {
		for pos, b := range p.small {
			if chunkOf(pos) == at {
				p.unplace(pos, b)
			}
		}
	})
	OnReset(func(p *Player, _ bool) {
		for pos, b := range p.small {
			p.unplace(pos, b)
		}
	})
}
