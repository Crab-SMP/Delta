package bridge

import (
	"strings"

	"github.com/ezchr/delta/bedrockpack/javapack"
	jitem "github.com/ezchr/go-mcjava/item"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Figures: players drawn from the skin the server sends instead of one signed by Mojang (javapack/crab_skin.go).
//   - The server's statues and placed heads: player list entries with a geometry of their own (figureGeometry), added,
//     spawned and taken off the list again. They are one display each.
//   - Emotes: a Java client cannot play an animation of the pack on a player. While one plays the player is
//     invisible and a figure with their skin plays it in their place.

const (
	figureGeometry = "geometry.crab."
	emoteRID       = uint64(1)<<60 | ownRID
	skinSide       = 64
)

type skinPixels [skinSide * skinSide]int32

type figureSkin struct {
	model string
	pix   *skinPixels
}

type figureState struct {
	waiting map[uuid.UUID]figureSkin // statues on the player list, not spawned yet
	skins   map[uuid.UUID]figureSkin // the players' own
	self    figureSkin
	emotes  map[uint64]*emote // by the player's runtime id
	next    uint64
}

type emote struct {
	rid   uint64 // of the figure
	e     *entity
	begun bool
}

// The base layer of a 64x64 skin and where the layer over it is.
var skinLayers = [6][6]int{{0, 0, 32, 16, 32, 0}, {16, 16, 24, 16, 16, 32}, {40, 16, 16, 16, 40, 32}, {0, 16, 16, 16, 0, 32}, {16, 48, 16, 16, 0, 48}, {32, 48, 16, 16, 48, 48}}

// readSkin puts a skin's two layers into one picture of 64x64 opaque colours, nil when it has another layout.
func readSkin(s *protocol.Skin) *skinPixels {
	w, h := int(s.SkinImageWidth), int(s.SkinImageHeight)
	if w < skinSide || w%skinSide != 0 || h != w && h*2 != w || len(s.SkinData) < w*h*4 {
		return nil
	}
	step, half := w/skinSide, h*2 == w
	at := func(u, v int) (rgb int32, alpha byte) {
		if half && v >= skinSide/2 { // an old skin has one arm and one leg
			switch {
			case v < 48:
				return 0, 0
			case u >= 16 && u < 32:
				u, v = u-16, v-32
			case u >= 32 && u < 48:
				u, v = u+8, v-32
			default:
				return 0, 0
			}
		}
		i := (v*step*w + u*step) * 4
		d := s.SkinData[i : i+4]
		return int32(d[0])<<16 | int32(d[1])<<8 | int32(d[2]), d[3]
	}
	out := &skinPixels{}
	for _, l := range skinLayers {
		for v := range l[3] {
			for u := range l[2] {
				c, _ := at(l[0]+u, l[1]+v)
				if !half || l[1] == 0 {
					if over, a := at(l[4]+u, l[5]+v); a > 127 {
						c = over
					}
				}
				out[(l[1]+v)*skinSide+l[0]+u] = c
			}
		}
	}
	return out
}

// dress colours a figure's item by its skin. key names the model (and the part) in Result.Skins.
func (me *modelEntity) dress(js *jitem.Stack, texels []uint16) {
	c := js.CustomModelData.Colors[:0]
	for _, t := range texels {
		c = append(c, me.pix[t])
	}
	js.CustomModelData.Colors = c
}

// figureEntry takes a player list entry that is a statue, or notes a player's skin. true: it is no player.
func (p *Player) figureEntry(en *protocol.PlayerListEntry) bool {
	st := &p.figs
	patch := string(en.Skin.SkinResourcePatch)
	statue := strings.Contains(patch, figureGeometry)
	f := figureSkin{model: javapack.SkinWide}
	switch {
	case statue && strings.Contains(patch, figureGeometry+"player_head"):
		f.model = javapack.SkinHead
	case statue && strings.Contains(patch, "_slim") || !statue && skinSlim(&en.Skin):
		f.model = javapack.SkinSlim
	}
	if f.pix = readSkin(&en.Skin); f.pix == nil {
		return statue
	}
	if statue {
		if st.waiting == nil {
			st.waiting = map[uuid.UUID]figureSkin{}
		}
		st.waiting[en.UUID] = f
		return true
	}
	if p.isSelf(en) {
		st.self = f
		return false
	}
	if st.skins == nil {
		st.skins = map[uuid.UUID]figureSkin{}
	}
	st.skins[en.UUID] = f
	return false
}

func (p *Player) figureModel(name string) (javapack.Entity, bool) {
	jp := p.packFor()
	if jp == nil {
		return javapack.Entity{}, false
	}
	m, ok := jp.res.Entities[name]
	return m, ok
}

// addFigure shows a statue. false: the packet adds a player.
func (p *Player) addFigure(pk *packet.AddPlayer) bool {
	f, ok := p.figs.waiting[pk.UUID]
	if !ok {
		return false
	}
	delete(p.figs.waiting, pk.UUID)
	m, ok := p.figureModel(f.model)
	if !ok {
		return true
	}
	meta := pk.EntityMetadata
	if meta == nil {
		meta = protocol.EntityMetadata{}
	}
	t := entityType{java: "minecraft:item_display"}
	e := &entity{rid: pk.EntityRuntimeID, uniq: pk.AbilityData.EntityUniqueID, bedrock: "delta:figure", t: t, java: t.java,
		uuid: entityUUID(pk.EntityRuntimeID), meta: protocol.EntityMetadata{}, pos: vec64(pk.Position), yaw: pk.Yaw, head: pk.Yaw}
	if !p.trackEntity(e) {
		return true
	}
	scale := float32(1)
	if v, ok := meta[protocol.EntityDataKeyScale].(float32); ok && v > 0 {
		scale = v
	}
	me := &modelEntity{m: m, base: m, look: -1, scale: scale * playerModel, script: 1, pix: f.pix}
	if f.model == javapack.SkinHead {
		me.scale *= 1.06 // the head's own boxes are a little inflated
	}
	p.keepModel(e.rid, me)
	p.showEntity(e)
	p.sendModelData(e, me, true)
	return true
}

func (p *Player) keepModel(rid uint64, me *modelEntity) {
	if p.packs.ents == nil {
		p.packs.ents = map[uint64]*modelEntity{}
	}
	p.packs.ents[rid] = me
}

// playEmote plays an animation of the packs on a player. false: rid is no player shown here.
func (p *Player) playEmote(rid uint64, pk *packet.AnimateEntity) bool {
	st := &p.figs
	var wearer *entity
	var skin figureSkin
	if rid == p.rem.gd.EntityRuntimeID {
		wearer, skin = p.worn.self, st.self
	} else if e := p.ents.shown[rid]; e != nil && e.t.kind&entPlayer != 0 {
		wearer, skin = e, st.skins[e.bedrockID]
	} else {
		return false
	}
	if wearer == nil || skin.pix == nil {
		return true
	}
	if em := st.emotes[rid]; em != nil {
		if me := p.packs.ents[em.rid]; me != nil && me.anim.model.Play(me.anim.st, pk.Animation, float64(pk.BlendOutTime), pk.StopCondition) {
			return true
		}
		p.endEmote(rid)
	}
	m, ok := p.figureModel(skin.model)
	if !ok || m.Anim == nil {
		return true
	}
	st.next++
	fr := emoteRID | st.next
	t := entityType{java: "minecraft:item_display"}
	e := &entity{rid: fr, uniq: int64(fr), bedrock: "delta:emote", t: t, java: t.java, uuid: entityUUID(fr), meta: protocol.EntityMetadata{}, props: wearer.props}
	self := wearer == p.worn.self
	e.pos, e.yaw = wearer.pos, wearer.yaw
	if self {
		e.pos, e.yaw = p.mv.pos, p.self.yaw
	}
	e.head = e.yaw
	me := &modelEntity{m: m, base: m, look: -1, scale: playerModel, script: 1, w: 0.6, h: 1.8, pix: skin.pix, always: self}
	if !self {
		me.scale *= float32(wearer.javaScale())
	}
	me.lift = p.riderLift(wearer, self)
	if me.anim = p.newModelAnim(e, m.Anim); me.anim == nil || !me.anim.model.Play(me.anim.st, pk.Animation, float64(pk.BlendOutTime), pk.StopCondition) {
		return true // no animation for a player's limbs
	}
	if !p.trackEntity(e) {
		return true
	}
	p.packs.animRankNow = true
	p.keepModel(fr, me)
	p.showEntity(e)
	p.sendModelData(e, me, true)
	if st.emotes == nil {
		st.emotes = map[uint64]*emote{}
	}
	st.emotes[rid] = &emote{rid: fr, e: wearer}
	wearer.emoting = e.id
	p.hideForEmote(wearer, self)
	p.sendPassengers(wearer)
	return true
}

// hideForEmote sends a player's visibility and equipment as they are with or without an emote.
func (p *Player) hideForEmote(e *entity, self bool) {
	if self {
		p.sendSelfSharedFlags()
		return
	}
	if e.spawned {
		p.sendEntityData(e, true)
		p.sendEquipment(e)
	}
}

func (p *Player) endEmote(rid uint64) {
	em := p.figs.emotes[rid]
	if em == nil {
		return
	}
	delete(p.figs.emotes, rid)
	p.dropWorn(em.rid)
	em.e.emoting = 0
	p.hideForEmote(em.e, em.e == p.worn.self)
	if em.e.spawned || em.e == p.worn.self {
		p.sendPassengers(em.e)
	}
}

func (p *Player) emoteTick() {
	if p.rem == nil {
		return
	}
	for rid, em := range p.figs.emotes {
		e, me := p.ents.shown[em.rid], p.packs.ents[em.rid]
		self := em.e == p.worn.self
		if e == nil || me == nil || !self && p.ents.shown[rid] != em.e || me.anim.st.Overlaid() == "" || self && p.self.dead {
			p.endEmote(rid)
			continue
		}
		e.pos, e.onGround = em.e.pos, em.e.onGround
		if self {
			e.pos, e.onGround = p.mv.pos, p.mv.onGround
		}
	}
}

func init() {
	OnTick((*Player).emoteTick)
	OnBedrock(packet.IDAnimateEntity, func(p *Player, pk *packet.AnimateEntity) {
		for _, rid := range pk.EntityRuntimeIDs {
			p.playEmote(rid, pk)
		}
	})
	OnReset(func(p *Player, newConn bool) {
		for _, em := range p.figs.emotes {
			em.e.emoting = 0
		}
		p.figs.emotes, p.figs.waiting = nil, nil
		if newConn {
			p.figs = figureState{}
		}
	})
}

// ownLook are the shared flags of the player's own that an emote and an outline add.
func (p *Player) ownLook() (v byte) {
	if e := p.worn.self; e != nil {
		if e.emoting != 0 {
			v |= 0x20
		}
		if e.glow > 0 {
			v |= 0x40
		}
	}
	return v
}

func (p *Player) skinTexels(key string) []uint16 {
	if jp := p.packFor(); jp != nil {
		return jp.res.Skins[key]
	}
	return nil
}
