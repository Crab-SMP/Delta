package bridge

import (
	"github.com/ezchr/go-mcjava/latest"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// Spectators. A Java client takes itself for one by its own row in the player list, not by the game mode event alone:
// without that it kept its hotbar and hand and was stopped by walls. To others a spectator is invisible, which Java
// wants said and a Bedrock client works out from the game type.

// sendOwnMode tells the client its game mode in its own row of the player list.
func (p *Player) sendOwnMode(mode int32) {
	w := p.pk()
	w.Byte(tabMode)
	w.VarInt(1)
	w.UUID(p.profile.UUID)
	w.VarInt(mode)
	p.send(latest.ClientboundPlayPlayerInfoUpdate, w)
}

// setSpectates shows or hides another player that became a spectator or is none any more.
func (p *Player) setSpectates(e *entity, mode int32) {
	on := mode == GameSpectator
	if e.spectates == on {
		return
	}
	if e.spectates = on; !e.spawned {
		return
	}
	p.sendEntityData(e, false)
	p.updateNameTag(e)
}

// look puts the spectator's camera into an entity (nil: back into the player).
func (p *Player) look(e *entity) {
	id := int32(SelfEntityID)
	if e != nil {
		id = e.id
	}
	if id == p.watches || e == nil && p.watches == 0 {
		return
	}
	if p.watches = id; e == nil {
		p.watches = 0
	}
	w := p.pk()
	w.VarInt(id)
	p.send(latest.ClientboundPlaySetCamera, w)
}

func (p *Player) spectates() bool { return p.rem != nil && p.self.mode == GameSpectator }

func init() {
	// A click on something while spectating: Java looks through its eyes.
	OnJava(latest.ServerboundPlaySpectatorAction, func(p *Player, r *wireReader) error {
		target := r.VarInt() - 1 // 0: none
		if r.Err != nil || !p.spectates() || target < 0 {
			return r.Err
		}
		if e, ok := p.ents.byJava[target]; ok && e.living() {
			p.look(e)
		}
		return nil
	})
	// The spectator's menu of players. Only an operator may go to them.
	OnJava(latest.ServerboundPlayTeleportToEntity, func(p *Player, r *wireReader) error {
		id := uuid.UUID(r.UUID())
		if r.Err != nil || !p.spectates() || p.self.opLevel < 4 {
			return r.Err
		}
		if te := p.ents.tab[id]; te != nil && te.bedrock != "" && validTarget(te.bedrock) {
			p.look(nil)
			p.runServerCommand(`/tp @s "` + te.bedrock + `"`)
		}
		return nil
	})
	OnJava(latest.ServerboundPlayPlayerInput, func(p *Player, r *wireReader) error {
		if r.Byte()&keyShift != 0 && r.Err == nil && p.watches != 0 {
			p.look(nil)
		}
		return r.Err
	})
	OnTick(func(p *Player) {
		if p.watches == 0 {
			return
		}
		if _, ok := p.ents.byJava[p.watches]; !ok || !p.spectates() {
			p.look(nil)
		}
	})
	OnReset(func(p *Player, newConn bool) { p.watches = 0 }) // the client's respawn looks through itself again
}

func validTarget(name string) bool {
	for _, c := range name {
		if c == '"' || c == '\\' || c < ' ' {
			return false
		}
	}
	return true
}

// hides reports whether a flag of an entity is set by its being a spectator.
func (e *entity) hides(flag int) bool { return e.spectates && flag == protocol.EntityDataFlagInvisible }
