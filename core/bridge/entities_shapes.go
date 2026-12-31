package bridge

import (
	"image/color"
	"math"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// A server can have the client draw a text in the world without an entity (PrimitiveShapes, what
// the script API's debug text sends). Java has a text display for it. The other shapes (lines,
// boxes ...) have no Java counterpart and are not shown.

const (
	shapeRID    = uint64(1) << 62 // the shapes' own runtime ids, apart from the server's actors
	shapeTagTop = 0.5             // a name tag stands this far over its actor: a shape's place is the text's
)

func init() {
	OnBedrock(packet.IDPrimitiveShapes, func(p *Player, pk *packet.PrimitiveShapes) {
		for i := range pk.Shapes {
			p.keepShape(&pk.Shapes[i])
		}
	})
	OnReset(func(p *Player, newConn bool) {
		if newConn {
			clear(p.shapes)
		}
		p.shapesDue = len(p.shapes) > 0
	})
	OnTick(func(p *Player) {
		if !p.shapesDue || !p.javaLoaded || p.world == nil || p.rem == nil {
			return
		}
		p.shapesDue = false
		n := 0
		for _, s := range p.shapes {
			if p.shapeHere(s) {
				p.primitiveShape(s)
				n++
			}
		}
		p.log.Info("floating texts shown", "here", n, "known", len(p.shapes), "dim", p.world.bdim)
	})
}

// keepShape remembers a shape and shows it when it is in the player's dimension. The server sends a
// shape once, whatever dimension the player is in, and a Bedrock client keeps it over a dimension
// change; the Java client's entities go with the dimension.
func (p *Player) keepShape(s *protocol.PrimitiveShape) {
	if _, ok := s.Type.Value(); !ok {
		delete(p.shapes, s.NetworkID)
		p.primitiveShape(s)
		return
	}
	if p.shapes == nil {
		p.shapes = map[uint64]*protocol.PrimitiveShape{}
	}
	kept := *s
	if old := p.shapes[s.NetworkID]; old != nil {
		kept = mergeShape(old, s)
	}
	if _, isText := kept.ExtraShapeData.(*protocol.TextShape); !isText {
		return
	}
	p.shapes[s.NetworkID] = &kept
	if p.shapesDue || !p.shapeHere(&kept) {
		return
	}
	p.primitiveShape(&kept)
}

// mergeShape is a shape after an update: the server sends only what changed (a new text comes without the
// place), and the client keeps the rest.
func mergeShape(old, s *protocol.PrimitiveShape) protocol.PrimitiveShape {
	m := *old
	if _, ok := s.DimensionID.Value(); ok {
		m.DimensionID = s.DimensionID
	}
	if _, ok := s.AttachedToEntityID.Value(); ok {
		m.AttachedToEntityID = s.AttachedToEntityID
	}
	if _, ok := s.Location.Value(); ok {
		m.Location = s.Location
	}
	if _, ok := s.Scale.Value(); ok {
		m.Scale = s.Scale
	}
	if _, ok := s.Rotation.Value(); ok {
		m.Rotation = s.Rotation
	}
	if _, ok := s.TotalTimeLeft.Value(); ok {
		m.TotalTimeLeft = s.TotalTimeLeft
	}
	if _, ok := s.MaxRenderDistance.Value(); ok {
		m.MaxRenderDistance = s.MaxRenderDistance
	}
	if _, ok := s.Colour.Value(); ok {
		m.Colour = s.Colour
	}
	if _, isText := s.ExtraShapeData.(*protocol.TextShape); isText {
		m.ExtraShapeData = s.ExtraShapeData
	}
	return m
}

func (p *Player) shapeHere(s *protocol.PrimitiveShape) bool {
	dim, ok := s.DimensionID.Value()
	return !ok || p.world != nil && dim == p.world.bdim
}

func (p *Player) primitiveShape(s *protocol.PrimitiveShape) {
	rid := shapeRID | s.NetworkID
	text, isText := s.ExtraShapeData.(*protocol.TextShape)
	pos, placed := s.Location.Value()
	// One on an entity (Geyser's text displays): its place is counted from the entity's.
	on, attached := s.AttachedToEntityID.Value()
	var holder *entity
	if attached && on != 0 && on != -1 {
		if holder = p.entityByUnique(on); holder == nil {
			placed = false
		}
	}
	// One that goes away by itself is not shown: nothing here would take it off again.
	left, timed := s.TotalTimeLeft.Value()
	if _, ok := s.Type.Value(); !ok || !isText || !placed || text.Text == "" || timed && left > 0 {
		if p.ents.shown[rid] != nil {
			p.removeEntity(rid, false)
		}
		return
	}
	pos[1] -= shapeTagTop
	off := vec64(pos)
	if holder != nil {
		at := off.Add(holder.pos)
		pos = mgl32.Vec3{float32(at[0]), float32(at[1]), float32(at[2])}
	}
	name := text.Text
	if c, ok := s.Colour.Value(); ok {
		name = nearestCode(c) + strings.ReplaceAll(name, "\n", "\n"+nearestCode(c))
	}
	if e := p.ents.shown[rid]; e != nil && e.pos == vec64(pos) && e.meta[protocol.EntityDataKeyName] == name && sameLook(e.shape, s) {
		return // sent again as it is
	} else if e != nil && e.spawned && holder == nil && e.pos == vec64(pos) {
		// Another text in the same place: the display stays, or a text that changes all the time (a colour
		// wave) would be a new one every tick and never be seen.
		e.meta[protocol.EntityDataKeyName], e.shape = name, s
		p.sendEntityData(e, true)
		return
	}
	p.addTextShape(&packet.AddActor{EntityUniqueID: int64(rid), EntityRuntimeID: rid, EntityType: "delta:text_shape", Position: pos,
		EntityMetadata: protocol.EntityMetadata{
			protocol.EntityDataKeyFlags:             int64(1)<<protocol.EntityDataFlagShowName | int64(1)<<protocol.EntityDataFlagAlwaysShowName,
			protocol.EntityDataKeyName:              name,
			protocol.EntityDataKeyAlwaysShowNameTag: byte(1),
		}}, s)
	if t := p.ents.shown[rid]; t != nil && holder != nil {
		t.shapeOff = off
		holder.shapes = append(removeShape(holder.shapes, rid), rid)
	}
}

func removeShape(s []uint64, rid uint64) []uint64 {
	return slices.DeleteFunc(s, func(r uint64) bool { return r == rid })
}

// moveShapes keeps the texts on e at their place over it.
func (p *Player) moveShapes(e *entity) {
	for _, rid := range e.shapes {
		if t := p.ents.shown[rid]; t != nil {
			p.moveEntity(t, e.pos.Add(t.shapeOff), 0, 0, 0, false, false)
		}
	}
}

// dropShapes takes the texts on e off with it.
func (p *Player) dropShapes(e *entity) {
	shapes := e.shapes
	e.shapes = nil
	for _, rid := range shapes {
		p.removeEntity(rid, false)
	}
}

// textCodes are the colours of the codes 0 to f.
var textCodes = [16][3]int{{0, 0, 0}, {0, 0, 170}, {0, 170, 0}, {0, 170, 170}, {170, 0, 0}, {170, 0, 170}, {255, 170, 0}, {170, 170, 170},
	{85, 85, 85}, {85, 85, 255}, {85, 255, 85}, {85, 255, 255}, {255, 85, 85}, {255, 85, 255}, {255, 255, 85}, {255, 255, 255}}

// nearestCode is the colour code closest to c: a shape's colour is the one its text starts in.
func nearestCode(c color.RGBA) string {
	best, at := 1<<30, 15
	for i, t := range textCodes {
		r, g, b := int(c.R)-t[0], int(c.G)-t[1], int(c.B)-t[2]
		if d := r*r + g*g + b*b; d < best {
			best, at = d, i
		}
	}
	return "\u00a7" + "0123456789abcdef"[at:at+1]
}

// sameLook reports whether two shapes are drawn alike but for their text and place.
func sameLook(a, b *protocol.PrimitiveShape) bool {
	if a == nil || b == nil {
		return false
	}
	x, _ := a.ExtraShapeData.(*protocol.TextShape)
	y, _ := b.ExtraShapeData.(*protocol.TextShape)
	return a.Scale == b.Scale && a.Rotation == b.Rotation && x != nil && y != nil && x.UseRotation == y.UseRotation &&
		x.BackgroundColour == y.BackgroundColour && x.DepthTest == y.DepthTest
}

// writeShapeLook writes how a text shape is drawn: turned with the viewer or standing at an angle, its
// size, its plate and whether walls hide it.
func writeShapeLook(d dataWriter, s *protocol.PrimitiveShape, name string) {
	text, _ := s.ExtraShapeData.(*protocol.TextShape)
	scale := float32(1)
	if v, ok := s.Scale.Value(); ok && v > 0 {
		scale = v
	}
	if d.head(edDisplayTranslation) {
		d.w.Float32(0)
		d.w.Float32(shapeTagTop + textShift(name)*scale)
		d.w.Float32(0)
	}
	if d.head(edDisplayScale) {
		d.w.Float32(scale)
		d.w.Float32(scale)
		d.w.Float32(scale)
	}
	billboard := byte(textBillboardAll)
	if text.UseRotation {
		billboard = 0
		if r, ok := s.Rotation.Value(); ok {
			yaw := float64(180-r[1]) * math.Pi / 180 / 2
			if d.head(edDisplayLeftRotation) {
				d.w.Float32(0)
				d.w.Float32(float32(math.Sin(yaw)))
				d.w.Float32(0)
				d.w.Float32(float32(math.Cos(yaw)))
			}
		}
	}
	d.byteVal(edDisplayBillboard, billboard)
	d.intVal(edDisplayBrightness, 15<<4|15<<20)
	d.floatVal(edDisplayViewRange, 2)
	d.intVal(edTextDisplayWidth, 4096) // Bedrock never wraps these
	if d.head(edTextDisplayText) {
		writeText(d.w, name)
	}
	style := byte(0)
	if back, ok := text.BackgroundColour.Value(); ok {
		d.intVal(edTextDisplayBack, int32(uint32(back.A)<<24|uint32(back.R)<<16|uint32(back.G)<<8|uint32(back.B)))
	} else {
		style |= textDefaultBack
	}
	if !text.DepthTest {
		style |= textSeeThrough
	}
	d.byteVal(edTextDisplayStyle, style)
}
