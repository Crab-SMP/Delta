package bridge

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/ezchr/delta/bedrockpack/anim"
	"github.com/ezchr/delta/bedrockpack/particles"
	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
)

// Large particles (particles.Sprite): item displays that show the effect's own picture, grow, turn and change as its
// file says, and go at the end of their life. The warning circles and shock rings of the bosses lie on the floor.

type sprite struct {
	*particles.Sprite
	id   int32
	age  int
	next int // the age it is looked at again
	look particles.Look
}

const (
	mostSprites = 160
	spriteUUID  = uint64(1) << 59
)

func spritePlaces() int {
	switch setting(modEffects) {
	case "off":
		return 0
	case "some":
		return mostSprites / 4
	}
	return mostSprites
}

func (p *Player) showSprite(s *particles.Sprite) {
	typ := p.ver().BuiltinID("minecraft:entity_type", "minecraft:item_display")
	if typ < 0 || len(p.sprites) >= spritePlaces() || p.packFor() == nil {
		return
	}
	l := s.At(0)
	if mgl64.Vec3(l.At).Sub(p.mv.pos).Len() > liveRange || !valid(l.At[0]) || !valid(l.At[1]) || !valid(l.At[2]) {
		return
	}
	sp := &sprite{Sprite: s, id: p.ents.next, look: l, next: 1}
	p.ents.next++
	w := p.pk()
	w.VarInt(sp.id)
	w.UUID(entityUUID(uint64(sp.id) | spriteUUID))
	w.VarInt(typ)
	w.Float64(l.At[0])
	w.Float64(l.At[1])
	w.Float64(l.At[2])
	w.LpVec3(0, 0, 0)
	w.Angle(0)
	w.Angle(0)
	w.Angle(0)
	w.VarInt(0)
	p.send(latest.ClientboundPlayAddEntity, w)
	w = p.pk()
	w.VarInt(sp.id)
	p.writeIntData(w, edDisplayBrightness, 15<<4|15<<20)
	if s.Facing != particles.FacesUp && p.dataHead(w, edDisplayBillboard) {
		turns := byte(3) // all the way
		if s.Facing == particles.FacesAround {
			turns = 1
		}
		w.Byte(turns)
	}
	p.writePose(w, sp.pose(l, l), true)
	p.writeSpriteItem(w, s, l)
	w.Byte(0xff)
	p.send(latest.ClientboundPlaySetEntityData, w)
	p.sprites = append(p.sprites, sp)
}

// pose is how the display stands for look l; it is where look at says and is moved from there.
func (sp *sprite) pose(l, at particles.Look) (ps anim.PartPose) {
	for i := range ps.T {
		ps.T[i] = float32(l.At[i] - at.At[i])
	}
	if sp.Facing != particles.FacesUp { // the translation turns with the billboard: only up and down are the world's
		ps.T[0], ps.T[2] = 0, 0
	}
	// A flat picture is its size; one of no thickness still has a size on the third axis.
	ps.S = [3]float32{float32(max(l.W*2, 0.01)), float32(max(l.H*2, 0.01)), 1}
	half := l.Turn * math.Pi / 360
	sin, cos := float32(math.Sin(half)), float32(math.Cos(half))
	if sp.Facing != particles.FacesUp {
		ps.Q = [4]float32{0, 0, sin, cos}
		return ps
	}
	// Laid on its back (a quarter about x), then turned about y.
	const q = math.Sqrt2 / 2
	ps.Q = [4]float32{-q * cos, q * sin, q * sin, q * cos}
	return ps
}

func (p *Player) writeSpriteItem(w *wire.Writer, s *particles.Sprite, l particles.Look) {
	p.dataHead(w, edItemDisplayItem)
	var js jitem.Stack
	js.Reset()
	js.ID, js.Count, js.ItemModel = javaPaper, 1, s.Sheet
	js.Add(jitem.CompItemModel)
	js.CustomModelData.Floats = append(js.CustomModelData.Floats[:0], float32(l.Tile))
	js.CustomModelData.Colors = append(js.CustomModelData.Colors[:0], int32(l.Colour))
	js.Add(jitem.CompCustomModelData)
	js.EncodeFor(w, p.win.proto())
}

func (p *Player) spriteTick() {
	if len(p.sprites) == 0 {
		return
	}
	live := p.sprites[:0]
	var gone []int32
	for _, sp := range p.sprites {
		if sp.age++; sp.age > sp.Life {
			gone = append(gone, sp.id)
			continue
		}
		live = append(live, sp)
		if sp.age < sp.next || sp.age >= sp.Life {
			continue
		}
		// What it is like when it is looked at the next time: the client gets there by then.
		ahead := min(sp.Every, sp.Life-sp.age)
		sp.next = sp.age + sp.Every
		l := sp.At(sp.age + ahead)
		first := sp.At(0)
		w := p.pk()
		w.VarInt(sp.id)
		p.writeIntData(w, edDisplayInterpDelay, 0)
		p.writeIntData(w, edDisplayInterpDuration, int32(ahead))
		p.writePose(w, sp.pose(l, first), true)
		if now := sp.At(sp.age); now.Tile != sp.look.Tile || now.Colour != sp.look.Colour {
			sp.look = now
			p.writeSpriteItem(w, sp.Sprite, now)
		}
		w.Byte(0xff)
		p.send(latest.ClientboundPlaySetEntityData, w)
	}
	clear(p.sprites[len(live):])
	p.sprites = live
	if len(gone) > 0 {
		w := p.pk()
		w.VarInt(int32(len(gone)))
		for _, id := range gone {
			w.VarInt(id)
		}
		p.send(latest.ClientboundPlayRemoveEntities, w)
	}
}

// molangNumbers are the variables a particle effect was spawned with, without their "variable.": numbers, and the
// members of a colour as name.r, name.g, name.b and name.a.
func molangNumbers(raw []byte) map[string]float64 {
	var vars []struct {
		Name  string `json:"name"`
		Value struct {
			Value json.RawMessage `json:"value"`
		} `json:"value"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &vars) != nil {
		return nil
	}
	out := map[string]float64{}
	for _, v := range vars[:min(len(vars), 64)] {
		name := strings.TrimPrefix(strings.ToLower(v.Name), "variable.")
		var f float64
		if json.Unmarshal(v.Value.Value, &f) == nil {
			out[name] = f
			continue
		}
		var members []struct {
			Name  string `json:"name"`
			Value struct {
				Value float64 `json:"value"`
			} `json:"value"`
		}
		if json.Unmarshal(v.Value.Value, &members) == nil {
			for _, m := range members {
				out[name+"."+strings.TrimPrefix(strings.ToLower(m.Name), ".")] = m.Value.Value
			}
		}
	}
	return out
}

func init() {
	OnTick((*Player).spriteTick)
	OnReset(func(p *Player, newConn bool) { p.sprites = nil })
}
