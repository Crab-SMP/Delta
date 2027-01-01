package bridge

// Layers are the models a pack draws over an entity or a player while a condition holds
// (javapack.Layer): glows and shells on mobs, and cosmetics a pack's player entity switches by the
// player's properties. Each layer shown is an item display of its own that rides its wearer, with
// its parts riding it when an animation moves them.

import (
	"math"
	"sync"

	"github.com/ezchr/go-mcjava/play"

	"github.com/ezchr/delta/bedrockpack/anim"
	"github.com/ezchr/delta/bedrockpack/javapack"
	"github.com/ezchr/delta/bedrockpack/molang"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"github.com/ezchr/go-mcjava/latest"
)

const (
	layerTicks  = 5    // ticks between reading the conditions
	layerRange  = 48.0 // players farther than this show none
	layerPeriod = 2    // ticks between animation steps
	// The height a Java player's passengers ride at, standing, sneaking and lying flat: a layer
	// drawn from the feet is moved down by it.
	rideStanding, rideSneaking, rideFlat = 1.8, 1.5, 0.6
	// Java turns a player's body at most this far from its head.
	bodyTurn = 50
	// The scale Bedrock draws a player at (its scripts.scale), which Java's model has built in.
	playerScale = 0.9375
)

type layerShown struct {
	l    *javapack.Layer
	cond *molang.Expr // nil: always
	g    *entity      // the layer's own display; nil: not shown
	me   *modelEntity
	yaw  byte
	due  uint64
}

type wearer struct {
	owner  *entity
	base   *modelEntity // a custom entity's model; nil for a player
	layers []*layerShown
	body   float32 // the yaw the layers are shown at
	grow   float32 // how much bigger than a player a mannequin wearer is shown (1: not)
	last   mgl64.Vec3
	shown  int
}

var layerConds sync.Map // Molang source -> *molang.Expr

func layerCond(src string) *molang.Expr {
	if src == "" {
		return nil
	}
	if x, ok := layerConds.Load(src); ok {
		return x.(*molang.Expr)
	}
	x, err := molang.Compile(src, nil)
	if err != nil {
		x = molang.Num(0)
	}
	layerConds.Store(src, x)
	return x
}

func init() {
	OnTick((*Player).layerTick)
	// The player's own properties (its other actor data is self.go's).
	OnBedrock(packet.IDSetActorData, func(p *Player, pk *packet.SetActorData) {
		if pk.EntityRuntimeID == p.rem.gd.EntityRuntimeID {
			p.applyProps(p.selfWearer(), pk.EntityProperties)
		}
	})
	OnReset(func(p *Player, newConn bool) {
		for rid, w := range p.packs.wear {
			p.dropWearer(rid, w)
		}
		if newConn {
			p.packs.self = nil
		}
	})
}

// selfWearer stands for the player itself among the entities layers ride.
func (p *Player) selfWearer() *entity {
	if p.packs.self == nil {
		p.packs.self = &entity{rid: p.rem.gd.EntityRuntimeID, id: SelfEntityID, bedrock: "minecraft:player",
			t: entityTypes["minecraft:player"], meta: protocol.EntityMetadata{}, spawned: true}
	}
	e := p.packs.self
	e.pos, e.yaw, e.head, e.onGround = p.mv.pos, p.mv.yaw, p.mv.yaw, p.mv.onGround
	e.flags = p.self.bflags
	if p.mv.keys&keyShift != 0 && !p.self.flying {
		e.flags |= 1 << protocol.EntityDataFlagSneaking
	}
	return e
}

func (p *Player) layerTick() {
	if p.rem == nil || p.rem.jpack == nil {
		return
	}
	ps := &p.packs
	ps.wearTicks++
	if ps.wearTicks%layerTicks == 0 {
		p.findWearers()
	}
	for rid, w := range ps.wear {
		if w.base == nil && rid == p.rem.gd.EntityRuntimeID {
			p.selfWearer()
		} else if p.ents.shown[rid] != w.owner || w.base != nil && ps.ents[rid] != w.base {
			p.dropWearer(rid, w)
			continue
		}
		if w.shown > 0 {
			p.moveLayers(w)
		}
	}
}

// findWearers reads the conditions of everything near that has layers.
func (p *Player) findWearers() {
	jp := p.packFor()
	if jp == nil {
		return
	}
	players := jp.res.PlayerLayers
	want := map[uint64]bool{}
	see := func(rid uint64, e *entity, base *modelEntity, layers []javapack.Layer) {
		// A custom entity keeps its layers at any distance: a sign or a glow may be all layers.
		if e == nil || !e.spawned || len(layers) == 0 || base == nil && rid != p.rem.gd.EntityRuntimeID && e.pos.Sub(p.mv.pos).Len() > layerRange {
			return
		}
		want[rid] = true
		w := p.packs.wear[rid]
		if w != nil && (w.owner != e || w.base != base) {
			p.dropWearer(rid, w)
			w = nil
		}
		if w == nil {
			w = &wearer{owner: e, base: base, body: e.yaw, last: e.pos, grow: 1}
			for i := range layers {
				w.layers = append(w.layers, &layerShown{l: &layers[i], cond: layerCond(layers[i].When)})
			}
			if p.packs.wear == nil {
				p.packs.wear = map[uint64]*wearer{}
			}
			p.packs.wear[rid] = w
		}
		p.readLayers(w)
	}
	if len(players) > 0 {
		if self := p.selfWearer(); len(self.props) > 0 {
			see(p.rem.gd.EntityRuntimeID, self, nil, players)
		}
		for rid, e := range p.ents.shown {
			if e.t.kind&entPlayer != 0 && len(e.props) > 0 {
				see(rid, e, nil, players)
			}
		}
	}
	for rid, me := range p.packs.ents {
		see(rid, p.ents.shown[rid], me, me.m.Layers)
	}
	for rid, e := range p.ents.shown { // entities a mannequin stands in for
		if st, ok := jp.res.StandIns[e.bedrock]; ok {
			see(rid, e, nil, st.Layers)
		}
	}
	for rid, w := range p.packs.wear {
		if !want[rid] {
			p.dropWearer(rid, w)
		}
	}
}

// readLayers shows the layers whose condition holds and takes the others away.
func (p *Player) readLayers(w *wearer) {
	e := w.owner
	st := &anim.State{}
	p.animInputs(e, &modelAnim{st: st}, 0)
	env := molang.NewEnv(st, 1)
	hidden := e.dead || e.flag(protocol.EntityDataFlagInvisible) || e.flag(protocol.EntityDataFlagSleeping) ||
		w.base == nil && e.id == SelfEntityID && p.self.mode == GameSpectator
	changed := false
	for _, ls := range w.layers {
		on := !hidden && (ls.cond == nil || ls.cond.Eval(env) != 0)
		switch {
		case on && ls.g == nil:
			changed = p.showLayer(w, ls) || changed
		case !on && ls.g != nil:
			p.hideLayer(w, ls)
			changed = true
		}
	}
	// A player's passengers are sent again now and then: a respawn takes them off.
	if changed || w.shown > 0 && p.packs.wearTicks%(20*layerTicks) == 0 {
		e.worn = e.worn[:0]
		for _, ls := range w.layers {
			if ls.g != nil {
				e.worn = append(e.worn, ls.g.id)
			}
		}
		p.sendPassengers(e)
	}
}

// lift is how far below the display's ride height a wearer's feet are.
func (w *wearer) lift() float32 {
	if w.base != nil {
		return 0 // a display's passengers ride where it is
	}
	h := float32(rideStanding)
	switch e := w.owner; {
	case e.flag(protocol.EntityDataFlagSwimming) || e.flag(protocol.EntityDataFlagGliding):
		h = rideFlat
	case e.flag(protocol.EntityDataFlagSneaking):
		h = rideSneaking
	}
	return -h * w.scale() * w.grow
}

func (w *wearer) scale() float32 {
	if w.base != nil {
		return w.base.scale
	}
	if s, ok := w.owner.meta[protocol.EntityDataKeyScale].(float32); ok && s > 0 {
		return s
	}
	return 1
}

func (p *Player) showLayer(w *wearer, ls *layerShown) bool {
	typ := p.ver().BuiltinID("minecraft:entity_type", "minecraft:item_display")
	if typ < 0 || ls.l.Entity.Model == "" {
		return false
	}
	o := w.owner
	g := &entity{id: p.ents.next, rid: o.rid, bedrock: o.bedrock, t: o.t, java: "minecraft:item_display",
		meta: o.meta, props: o.props, flags: o.flags, flags2: o.flags2, pos: o.pos, yaw: w.body, head: w.body, spawned: true}
	p.ents.next++
	me := &modelEntity{m: ls.l.Entity, scale: w.scale(), script: 1, lift: w.lift()}
	me.anim = p.newModelAnim(g, ls.l.Entity.Anim)
	p.animBundle(true)
	defer p.animBundle(false)
	pw := p.pk()
	pw.VarInt(g.id)
	pw.UUID(entityUUID(uint64(g.id) | 1<<60))
	pw.VarInt(typ)
	pw.Float64(g.pos[0])
	pw.Float64(g.pos[1])
	pw.Float64(g.pos[2])
	pw.LpVec3(0, 0, 0)
	pw.Angle(0)
	pw.Angle(g.yaw)
	pw.Angle(g.yaw)
	pw.VarInt(0)
	p.send(latest.ClientboundPlayAddEntity, pw)
	if me.anim != nil {
		// The file's scale, as it stands a second after the model appears: one that fades a model
		// in by its age would otherwise leave a still one at nothing.
		p.animInputs(g, me.anim, 1)
		me.anim.st.Step(1)
		me.anim.lastStep = p.packs.animTicks
		me.script = float32(me.anim.st.Scale())
	}
	p.sendModelData(g, me, true)
	if me.anim != nil && ls.l.Entity.Anim.Moves() {
		p.animStart(g, me, layerPeriod, false)
	}
	// A mannequin that stands in for an entity its file draws bigger than a player is scaled
	// as its layers are.
	if w.base == nil && o.bedrock != "minecraft:player" && w.grow == 1 && me.script > 0 {
		if k := me.script / playerScale; math.Abs(float64(k-1)) > 0.02 {
			w.grow = k
			p.sendEntityAttributes(o.id, []string{"minecraft:scale"}, []float64{o.javaScale() * float64(k)})
		}
	}
	ls.g, ls.me, ls.yaw, ls.due = g, me, angleByte(g.yaw), p.packs.wearTicks+layerPeriod
	w.shown++
	return true
}

func (p *Player) hideLayer(w *wearer, ls *layerShown) {
	p.dropAnimParts(ls.g, ls.me)
	pw := p.pk()
	pw.VarInt(1)
	pw.VarInt(ls.g.id)
	p.send(latest.ClientboundPlayRemoveEntities, pw)
	ls.g, ls.me = nil, nil
	w.shown--
}

func (p *Player) dropWearer(rid uint64, w *wearer) {
	for _, ls := range w.layers {
		if ls.g != nil {
			p.hideLayer(w, ls)
		}
	}
	w.owner.worn = w.owner.worn[:0]
	delete(p.packs.wear, rid)
}

// turnBody keeps a player's body yaw as a Java client does: towards where it walks, and never far
// from where it looks.
func (w *wearer) turnBody() {
	e := w.owner
	d := e.pos.Sub(w.last)
	w.last = e.pos
	if w.base != nil {
		w.body = e.yaw
		return
	}
	wrap := func(a float64) float64 { return math.Remainder(a, 360) }
	look := float64(e.head)
	body := float64(w.body)
	if h := math.Hypot(d[0], d[2]); h > 0.03 && h < 16 {
		to := math.Atan2(d[2], d[0])*180/math.Pi - 90
		if math.Abs(wrap(to-look)) > 100 { // walking backwards
			to += 180
		}
		body += wrap(to-body) * 0.3
	}
	if off := wrap(look - body); off > bodyTurn {
		body = look - bodyTurn
	} else if off < -bodyTurn {
		body = look + bodyTurn
	}
	w.body = float32(body)
}

// moveLayers turns, lifts and animates a wearer's layers (their position is the wearer's: they
// ride it).
func (p *Player) moveLayers(w *wearer) {
	w.turnBody()
	o := w.owner
	lift, scale, yaw := w.lift(), w.scale(), angleByte(w.body)
	for _, ls := range w.layers {
		g, me := ls.g, ls.me
		if g == nil {
			continue
		}
		g.pos, g.yaw, g.head, g.meta, g.props, g.flags, g.flags2, g.onGround = o.pos, w.body, w.body, o.meta, o.props, o.flags, o.flags2, o.onGround
		moved := lift != me.lift || scale != me.scale
		me.lift, me.scale = lift, scale
		if moved {
			p.sendModelData(g, me, false)
		}
		turned := yaw != ls.yaw
		ls.yaw = yaw
		if turned {
			pw := p.pk()
			play.MoveEntityRot(pw, p.ver(), &play.Move{ID: g.id, Yaw: yaw})
			p.send(latest.ClientboundPlayMoveEntityRot, pw)
		}
		if me.anim != nil && me.anim.parts != nil && (moved || p.packs.wearTicks >= ls.due) {
			p.animStep(g, me, float64(layerPeriod)/20)
			ls.due = p.packs.wearTicks + layerPeriod
		}
	}
}
