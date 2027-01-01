package bridge

import (
	"math"
	"strings"

	"github.com/ezchr/delta/bedrockpack/anim"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/play"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Worn models (javapack.Result.Worn): wings, capes, pets and the like that a pack draws on players by
// their properties. Each one that holds is a custom model of the bridge's own (entities_custom.go,
// animated like any) that rides the wearer, turned with the body the way the Java client turns it.

const (
	ownRID      = uint64(1) << 40 // no Java id reaches it: entityUUID also marks those with the high bits, and a Java client refuses a UUID it has
	wornRID     = uint64(1)<<61 | ownRID
	riderHeight = 1.8    // where a player's riders sit
	playerModel = 0.9375 // both editions draw a player's model at this size
	wornRescan  = 20
)

type wearer struct {
	e     *entity // the wearer; the player's own is made here
	self  bool
	dirty bool
	on    map[int]uint64 // look -> the runtime id of its model
	body  float64        // the body's yaw as the client has it
	last  mgl64.Vec3
	scale float32
	sneak bool
}

type wornState struct {
	by   map[uint64]*wearer
	next uint64
	self *entity
}

func wears(e *entity) bool {
	return e.t.kind&entPlayer != 0 || strings.HasSuffix(e.bedrock, ":cosmetic_display")
}

func (p *Player) wornChanged(rid uint64) {
	st := &p.worn
	if p.rem == nil {
		return
	}
	if rid == p.rem.gd.EntityRuntimeID {
		return // a client cannot say whether it is in first person, so nobody sees their own
	}
	e := p.ents.shown[rid]
	if e == nil || !wears(e) {
		return
	}
	if w := st.by[rid]; w != nil && w.e == e {
		w.dirty = true
		return
	}
	p.dropWearer(rid)
	p.addWearer(rid, &wearer{e: e, dirty: true, body: float64(e.yaw), last: e.pos})
}

func (p *Player) addWearer(rid uint64, w *wearer) {
	if p.worn.by == nil {
		p.worn.by = map[uint64]*wearer{}
	}
	w.on = map[int]uint64{}
	p.worn.by[rid] = w
}

func (p *Player) dropWearer(rid uint64) {
	w := p.worn.by[rid]
	if w == nil {
		return
	}
	for _, id := range w.on {
		p.dropWorn(id)
	}
	delete(p.worn.by, rid)
	w.e.worn = nil
}

// undress takes everything off a wearer until the next dressWearer.
func (p *Player) undress(w *wearer) {
	for _, id := range w.on {
		p.dropWorn(id)
	}
	clear(w.on)
	w.e.worn, w.dirty = nil, true
}

// farJump is how far a player has to get in one move for what rides it to be made again.
const farJump = 8

// jumpedFar is called after a player was put somewhere else (a teleport, a respawn). A Java client moves riders along
// only while it ticks what they ride, and it ticks nothing in chunks it does not have: a player's cosmetics and name
// stayed where the player had been.
func (p *Player) jumpedFar(e *entity) {
	if w := p.worn.by[e.rid]; w != nil && w.e == e && len(w.on) > 0 {
		p.undress(w)
		w.last = e.pos
	}
	if p.figs.emotes[e.rid] != nil {
		p.endEmote(e.rid)
	}
	if e.tag.display != 0 {
		p.removeTagDisplay(e, false)
		e.tag.key = ""
		p.updateNameTag(e)
	}
	p.sendPassengers(e)
}

func (p *Player) dropWorn(rid uint64) {
	if me := p.packs.ents[rid]; me != nil {
		p.dropAnimParts(p.ents.shown[rid], me)
		delete(p.packs.ents, rid)
	}
	p.removeEntity(rid, false)
}

// dressWearer shows the looks that hold now and takes the others off.
func (p *Player) dressWearer(w *wearer) {
	jp := p.packFor()
	if jp == nil {
		return
	}
	// In the water and on an elytra the whole body turns over: what rides it would hang in the air.
	hidden := w.e.flag(protocol.EntityDataFlagInvisible) || w.e.flag(protocol.EntityDataFlagSwimming) || w.e.flag(protocol.EntityDataFlagGliding)
	scale := float32(w.e.javaScale())
	if w.self {
		scale = 1
	}
	changed := false
	for i := range jp.res.Worn {
		l := &jp.res.Worn[i]
		// The player's own aura would be around the camera.
		want := !hidden && lookShown(l.Cond, w.e) && !(w.self && strings.Contains(l.Cond, "cosmetic_void"))
		rid, on := w.on[i]
		if on && (!want || scale != w.scale) {
			p.dropWorn(rid)
			delete(w.on, i)
			on, changed = false, true
		}
		if !want || on {
			continue
		}
		p.worn.next++
		rid = wornRID | p.worn.next
		t := entityType{java: "minecraft:item_display"}
		e := &entity{rid: rid, uniq: int64(rid), bedrock: "delta:worn", t: t, java: t.java, uuid: entityUUID(rid),
			meta: protocol.EntityMetadata{}, props: w.e.props, pos: w.last, yaw: float32(w.body), head: float32(w.body)}
		if !p.trackEntity(e) {
			continue
		}
		me := &modelEntity{m: l.Ent, base: l.Ent, look: -1, scale: scale * playerModel, script: 1, lift: p.riderLift(w.e, w.self), bright: l.Bright, inside: l.Inside, onHead: strings.Contains(l.Cond, "cosmetic_head")}
		me.anim = p.newModelAnim(e, l.Ent.Anim)
		p.packs.animRankNow = p.packs.animRankNow || me.anim != nil
		if p.packs.ents == nil {
			p.packs.ents = map[uint64]*modelEntity{}
		}
		p.packs.ents[rid] = me
		p.showEntity(e)
		p.sendModelData(e, me, true)
		w.on[i] = rid
		changed = true
	}
	w.scale = scale
	if !changed {
		return
	}
	w.e.worn = w.e.worn[:0]
	for _, rid := range w.on {
		if e := p.ents.shown[rid]; e != nil {
			w.e.worn = append(w.e.worn, e.id)
		}
	}
	p.sendPassengers(w.e)
	if w.self {
		p.log.Info("own cosmetics shown", "models", len(w.on))
	}
}

func wrapDegrees(d float64) float64 {
	d = math.Mod(d, 360)
	if d >= 180 {
		return d - 360
	}
	if d < -180 {
		return d + 360
	}
	return d
}

// turnBody turns a body as Java's client does (LivingEntity.tick): towards where it walks, and never more
// than 50 degrees from where the head looks.
func turnBody(body, head, dx, dz float64) float64 {
	to := body
	if dx*dx+dz*dz > 0.0025 {
		to = math.Atan2(dz, dx)*180/math.Pi - 90
		if off := math.Abs(wrapDegrees(head) - wrapDegrees(to)); off > 95 && off < 265 {
			to -= 180
		}
	}
	body += wrapDegrees(to-body) * 0.3
	if off := wrapDegrees(head - body); math.Abs(off) > 50 {
		body += off - math.Copysign(50, off)
	}
	return body
}

func (p *Player) wornTick() {
	st := &p.worn
	if p.rem == nil || !p.javaLoaded || len(st.by) == 0 {
		return
	}
	for rid, w := range st.by {
		pos, head := w.e.pos, float64(w.e.head)
		if w.self {
			pos, head = p.mv.pos, float64(p.self.yaw)
		} else if p.ents.shown[rid] != w.e {
			p.dropWearer(rid)
			continue
		} else if !w.e.spawned {
			if len(w.on) > 0 {
				p.undress(w)
			}
			continue // its skin is being looked up: what it wears would stand there alone
		}
		if w.e.t.kind&entPlayer != 0 || w.self {
			w.body = turnBody(w.body, head, pos[0]-w.last[0], pos[2]-w.last[2])
		} else {
			w.body = float64(w.e.yaw)
		}
		w.last = pos
		if w.dirty || p.packs.animTicks%wornRescan == rid%wornRescan && float32(w.e.javaScale()) != w.scale && !w.self {
			w.dirty = false
			p.dressWearer(w)
		}
		sneak := w.e.flag(protocol.EntityDataFlagSneaking)
		lifts := sneak != w.sneak
		w.sneak = sneak
		for _, id := range w.on {
			e, me := p.ents.shown[id], p.packs.ents[id]
			if e == nil || me == nil {
				continue
			}
			if lifts {
				me.lift = p.riderLift(w.e, w.self)
				if me.anim != nil && me.anim.parts != nil {
					for i := range me.anim.parts {
						me.anim.parts[i].hasSent = false // the next step says all of them again
					}
				} else {
					p.sendModelData(e, me, false)
				}
			}
			e.pos = pos
			yaw := float32(w.body)
			if me.onHead {
				yaw = float32(head)
			}
			if me.anim != nil && me.anim.parts != nil {
				p.turnParts(me, angleByte(yaw))
			} else if angleByte(yaw) != angleByte(e.yaw) {
				r := p.pk()
				play.MoveEntityRot(r, p.ver(), &play.Move{ID: e.id, Yaw: angleByte(yaw)})
				p.send(latest.ClientboundPlayMoveEntityRot, r)
			}
			e.yaw, e.head = yaw, yaw
		}
	}
}

func init() {
	OnTick((*Player).wornTick)
	OnBedrock(packet.IDAddPlayer, func(p *Player, pk *packet.AddPlayer) {
		if e := p.ents.shown[pk.EntityRuntimeID]; e != nil {
			p.applyProps(e, pk.EntityProperties)
		}
		p.wornChanged(pk.EntityRuntimeID)
	})
	OnBedrock(packet.IDAddActor, func(p *Player, pk *packet.AddActor) { p.wornChanged(pk.EntityRuntimeID) })
	OnBedrock(packet.IDSetActorData, func(p *Player, pk *packet.SetActorData) {
		if p.rem != nil && pk.EntityRuntimeID == p.rem.gd.EntityRuntimeID {
			if p.worn.self == nil {
				p.worn.self = &entity{id: SelfEntityID, rid: pk.EntityRuntimeID, bedrock: "minecraft:player", meta: protocol.EntityMetadata{}, props: map[string]any{}}
			}
			e := p.worn.self
			if f, ok := pk.EntityMetadata[protocol.EntityDataKeyFlags].(int64); ok {
				e.flags = f
			}
			p.applyProps(e, pk.EntityProperties)
		}
		_, flags := pk.EntityMetadata[protocol.EntityDataKeyFlags]
		if flags || len(pk.EntityProperties.IntegerProperties) > 0 || len(pk.EntityProperties.FloatProperties) > 0 {
			p.wornChanged(pk.EntityRuntimeID)
		}
	})
	OnReset(func(p *Player, newConn bool) {
		p.worn.by = nil
		if newConn {
			p.worn = wornState{}
		} else if p.worn.self != nil {
			p.worn.self.worn, p.worn.self.glow = nil, 0
		}
	})
}

// riderLift is how high a player's riders sit: by its height, which is less when it sneaks. The body leans over
// by 0.2 then, and what it wears goes down with it.
func (p *Player) riderLift(e *entity, self bool) float32 {
	h := float32(riderHeight)
	if e.flag(protocol.EntityDataFlagSneaking) {
		h = 1.5 + 0.2
	}
	if !self {
		h *= float32(e.javaScale())
	}
	return h
}

// turnParts turns an animated model at once: its own steps come every few ticks, a body turns in each.
func (p *Player) turnParts(me *modelEntity, yaw byte) {
	a := me.anim
	if a.sentYaw == yaw {
		return
	}
	a.sentYaw = yaw
	for i := range a.parts {
		w := p.pk()
		play.MoveEntityRot(w, p.ver(), &play.Move{ID: a.parts[i].id, Yaw: yaw})
		p.send(latest.ClientboundPlayMoveEntityRot, w)
	}
}

// placed turns a part inside out when only the insides of its boxes are to show: a negative size turns every face
// round, and a box about its own middle stays where it is.
func (me *modelEntity) placed(ps anim.PartPose) anim.PartPose {
	if me.inside {
		for i := range ps.S {
			ps.S[i] = -ps.S[i]
		}
	}
	return ps
}
