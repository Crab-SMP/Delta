package bridge

import (
	"strings"

	"github.com/ezchr/go-mcjava/latest"
)

// A player's coloured outline (properties crab:glow, a cosmetic, and crab:outline, a faction mate) as Java's own: the
// glowing flag and the colour of the player's team. Java draws it through walls; a cosmetic must not give anyone away,
// so that one is only on while the player is in sight. A mate's outline is meant to be seen through walls.

const (
	glowEvery = 8  // ticks between looks
	glowStep  = 2  // looks per colour of a changing glow
	glowRange = 64 // blocks
)

// The colours by the property's value (from 1), as Minecraft's colour codes: several take turns.
// Options glow_colours and outline_colours, comma separated.
func glowColours(key, def string) []string { return strings.Split(option(key, def), ",") }

const (
	defGlow    = "3,2,f,7,6,e,d,b,4,5,9,7,8,c6eab9d,4c6e,a23b,95d"
	defOutline = "c,4,6,e,a,2,b,3,9,5,d,f"
)

func lookNumber(e *entity, name string) int {
	switch v := e.props[name].(type) {
	case int32:
		return int(v)
	case float32:
		return int(v)
	}
	return 0
}

// glowOf is the colour an entity's outline has now, -1 for none, and whether it needs a line of sight.
func glowOf(e *entity, beat uint64) (colour int32, sight bool) {
	pick := func(key, def string, n int) int32 {
		c := glowColours(key, def)
		if n < 1 || n > len(c) || c[n-1] == "" {
			return -1
		}
		s := c[n-1]
		return int32(strings.IndexByte("0123456789abcdef", s[beat/glowStep%uint64(len(s))]))
	}
	if n := lookNumber(e, "crab:outline"); n > 0 {
		return pick("outline_colours", defOutline, n), false
	}
	return pick("glow_colours", defGlow, lookNumber(e, "crab:glow")), true
}

func (p *Player) glowTick() {
	st := &p.glow
	if st.ticks++; st.ticks%glowEvery != 0 || p.rem == nil || !p.javaLoaded {
		return
	}
	beat := st.ticks / glowEvery
	if e := p.worn.self; e != nil {
		c, _ := glowOf(e, beat)
		if c != e.glow-1 {
			on := (c >= 0) != (e.glow > 0)
			e.glow = c + 1
			p.sendSelfColour(c)
			if on {
				p.sendSelfSharedFlags()
			}
		}
	}
	for _, e := range p.ents.shown {
		if e.t.kind&entPlayer == 0 || !e.spawned || e.glow == 0 && len(e.props) == 0 {
			continue
		}
		c, sight := glowOf(e, beat)
		if c >= 0 && sight {
			me := modelEntity{w: 0.6, h: 1.8, scale: 1, script: 1}
			if e.pos.Sub(p.mv.pos).Len() > glowRange || !p.sightLine(e, &me) {
				c = -1
			}
		}
		if c == e.glow-1 {
			continue
		}
		on := (c >= 0) != (e.glow > 0)
		e.glow = c + 1
		p.sendTeamAgain(e)
		if on {
			p.sendEntityData(e, true)
		}
	}
}

// sentTeam is what a player's team was last sent with.
type sentTeam struct {
	visibility, colour int32
	prefix, suffix     string
}

func (p *Player) sendTeamAgain(e *entity) {
	if te := p.ents.tab[e.uuid]; te != nil && e.tag.team != "" {
		s := e.tag.sent
		p.sendTeam(e, te, s.visibility, s.prefix, s.suffix, s.colour)
	}
}

func (p *Player) sendSelfColour(colour int32) {
	if !p.self.selfTeam {
		return
	}
	w := p.pk()
	w.String(selfTeamName)
	w.Byte(teamUpdate)
	writeText(w, "")
	writeText(w, "")
	writeText(w, "")
	w.VarInt(0)
	w.VarInt(1)
	w.Bool(colour >= 0)
	if colour >= 0 {
		w.VarInt(colour)
	}
	w.Byte(0)
	p.send(latest.ClientboundPlaySetPlayerTeam, w)
}

func init() { OnTick((*Player).glowTick) }
