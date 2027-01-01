package bridge

import (
	"time"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// Hit sounds with nothing being hit. On Bedrock every swing is heard, by everybody around: "attack.nodamage" for one at
// the air, "attack.strong" for one at anything, also an NPC that takes no harm. Java plays both only when a blow lands,
// so a Java player in a busy spawn heard thuds all the time. Here
//   - another player's swing at the air is silent,
//   - another player's blow waits a moment and is heard when something near them was hurt,
//   - a hit sound of the server's scripts is heard when somebody is where it comes from. These carry no dimension, and the
//     dimensions lie over each other. Their "hit" is Java's own hurt sound made for Bedrock players; a Java client has
//     it from the hurt itself and got it twice.

const (
	blowWait  = 5 // ticks: the engine lands a Java PvP hit a tick or two after the blow
	blowReach = 7.0
	hitNear   = 5.0
)

// hitSounds are the sounds the engine's Java PvP plays where a blow lands (scripts/gameplay/javapvp/hit.ts).
var hitSounds = map[string]bool{"knockback": true, "sweep": true, "critical_hit": true, "game.player.hurt": true, "game.player.attack.strong": true,
	"game.player.attack.nodamage": true}

// keptBack reports whether a named sound is a hit nobody is there for.
func (p *Player) keptBack(name string, pos mgl64.Vec3) bool {
	if name == "hit" || hitSounds[name] && !p.somebodyAt(pos) {
		p.hits.quiet++
		return true
	}
	return false
}

type blow struct {
	by   *entity
	at   mgl64.Vec3
	left int
}

type hurtPlace struct {
	rid uint64
	at  mgl64.Vec3
	t   time.Time
}

type hitState struct {
	blows []blow
	hurts []hurtPlace
	quiet int // sounds kept back since the last line in the log
	ticks int
}

// othersBlow takes a swing sound of another player; true: it is dealt with.
func (p *Player) othersBlow(ev string, e *entity, java string, pos mgl64.Vec3) bool {
	if java != "player" {
		return false
	}
	h := &p.hits
	if ev == "attack.nodamage" || e == nil {
		h.quiet++
		return true
	}
	if p.hurtNear(pos, e.rid) {
		p.playBlow(e)
	} else if len(h.blows) < 32 {
		h.blows = append(h.blows, blow{e, pos, blowWait})
	}
	return true
}

func (p *Player) playBlow(e *entity) {
	p.sendSoundEntity("entity.player.attack.strong", srcPlayers, e.id, 1, voicePitch(false))
}

func (p *Player) hurtNear(pos mgl64.Vec3, by uint64) bool {
	for _, h := range p.hits.hurts {
		if h.rid != by && time.Since(h.t) < blowWait*50*time.Millisecond && h.at.Sub(pos).Len() < blowReach {
			return true
		}
	}
	return false
}

func (p *Player) hurtSeen(rid uint64, at mgl64.Vec3) {
	h := &p.hits
	h.hurts = append(h.hurts, hurtPlace{rid, at, time.Now()})
	if len(h.hurts) > 32 {
		h.hurts = h.hurts[1:]
	}
}

// somebodyAt reports whether the player or a living thing they can see is about where a sound comes from.
func (p *Player) somebodyAt(pos mgl64.Vec3) bool {
	if p.mv.pos.Sub(pos).Len() < hitNear {
		return true
	}
	for _, e := range p.ents.shown {
		if e.spawned && e.living() && e.pos.Sub(pos).Len() < hitNear {
			return true
		}
	}
	return false
}

func (p *Player) hitsTick() {
	h := &p.hits
	live := h.blows[:0]
	for _, b := range h.blows {
		if !b.by.spawned {
			continue
		}
		if p.hurtNear(b.at, b.by.rid) {
			p.playBlow(b.by)
		} else if b.left--; b.left > 0 {
			live = append(live, b)
		} else {
			h.quiet++
		}
	}
	clear(h.blows[len(live):])
	h.blows = live
	if h.ticks++; h.ticks%1200 == 0 && h.quiet > 0 {
		p.log.Info("hit sounds kept back", "count", h.quiet)
		h.quiet = 0
	}
}

func init() {
	OnTick((*Player).hitsTick)
	OnBedrock(packet.IDActorEvent, func(p *Player, pk *packet.ActorEvent) {
		if pk.EventType != packet.ActorEventHurt && pk.EventType != packet.ActorEventDeath {
			return
		}
		if pk.EntityRuntimeID == p.rem.gd.EntityRuntimeID {
			p.hurtSeen(pk.EntityRuntimeID, p.mv.pos)
		} else if e := p.ents.shown[pk.EntityRuntimeID]; e != nil {
			p.hurtSeen(pk.EntityRuntimeID, e.pos)
		}
	})
	OnReset(func(p *Player, newConn bool) { p.hits = hitState{} })
}
