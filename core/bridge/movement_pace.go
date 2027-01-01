package bridge

import (
	"math"

	"github.com/ezchr/go-mcjava/latest"

	"delta/core/internal/bdsphys"
	"delta/core/internal/javaphys"
)

// Honey, soul sand, an item in use and a diagonal slow the two players on the ground by different factors, for as
// long as it lasts. The Java client gets another walking speed then instead of a push every tick. What the
// speed is comes from the two simulations: both run on endless ground of the block stood on.
//
// On honey and soul sand the speed also dies at another rate, which shows at every turn, start and stop: no
// walking speed makes up for that. The client's movement efficiency, which takes from Java's slowing by those
// blocks, is set so that both lose the same part of their speed in a tick.

// pace is the factor on the client's walking speed, and what it keeps of it on a block that slows.
type pace struct {
	off   float64    // what the client has, less 1
	keeps float64    // and the part of its speed a slowing block leaves it a tick (0: as its gear has it)
	way   []paceSent // on its way there
	made  paceKey    // what the last one was made for
	id    int32
}

type paceSent struct {
	id       int32 // of the ping behind it
	k, keeps float64
	tick     uint64 // the input it was sent after
}

// paceKey is all that a pace depends on.
type paceKey struct {
	in, under       paceBlock
	move            [2]float64
	sneak, use, run bool
	slow            float32
	bds             bdsphys.Attributes
	java            javaphys.Attributes
}

type paceBlock struct {
	kind     bdsphys.Kind
	friction float32
}

const (
	paceWarm = 12 // ticks until both walk evenly
	paceLook = 8  // and those that are measured
	paceMost = 0.004
	javaWalk = 0.1 // the walking speed the client's field of view goes by
)

// sent is the pace the client has when all is there.
func (c *pace) sent() float64 {
	if n := len(c.way); n > 0 {
		return c.way[n-1].k
	}
	return 1 + c.off
}

// keepsSent is the same for the slowing blocks.
func (c *pace) keepsSent() float64 {
	if n := len(c.way); n > 0 {
		return c.way[n-1].keeps
	}
	return c.keeps
}

// paceAt is the pace the client has i ticks from now.
func (m *movement) paceAt(i int) (k, keeps float64) {
	k, keeps = 1+m.pace.off, m.pace.keeps
	for _, s := range m.pace.way {
		if s.tick+uint64(m.lagTicks()) <= m.tick+uint64(i) {
			k, keeps = s.k, s.keeps
		}
	}
	return k, keeps
}

// columnWorld is endless ground: the blocks over and under one place, everywhere.
type columnWorld struct {
	*moveWorld
	x, z int
}

func (c columnWorld) Block(_, y, _ int) bdsphys.Block      { return c.moveWorld.Block(c.x, y, c.z) }
func (c columnWorld) JavaBlock(_, y, _ int) javaphys.Block { return c.moveWorld.JavaBlock(c.x, y, c.z) }

// keepsOn is the part of its speed sideways the client is to keep by the block that slows it at height y, so that
// it loses as much in a tick as the server's player does on the ground there (0: no such block). Java's own
// friction is the usual 0.6 on both; honey's is higher on Bedrock, which then drags a standing player by its
// speed down.
func (c columnWorld) keepsOn(y float64, sneaking bool) float64 {
	b := c.Block(c.x, int(mfloor(y)), c.z)
	if b.Kind != bdsphys.KindSoulSand && b.Kind != bdsphys.KindHoney {
		b = c.Block(c.x, int(mfloor(y-0.500001)), c.z)
	}
	switch b.Kind {
	case bdsphys.KindSoulSand:
		return 1
	case bdsphys.KindHoney:
		if sneaking {
			return 1 // not dragged: as little slowing as there is
		}
		return min(float64(b.Friction)*(0.4-restFall*0.2)/0.6, 1)
	}
	return 0
}

// keepPace gives the client the walking speed that takes it as far as the server's player on this ground.
func (p *Player) keepPace(w *moveWorld, ji javaphys.Input) {
	m := &p.mv
	s := &m.sim
	if p.self.canFly() { // the abilities that go with it would undo a flight just begun
		if m.pace.sent() != 1 || m.pace.keepsSent() != 0 {
			p.sendPace(1, 0)
		}
		return
	}
	if ji.Move == [2]float64{} {
		return
	}
	// In the air nothing goes by the walking speed. One for other keys is taken back there, before the landing.
	if was := &m.pace.made; (!s.srv.OnGround || !s.cli.OnGround) && m.pace.sent() != 1 &&
		(was.move != ji.Move || was.sneak != ji.Shift || was.use != ji.Using || was.run != ji.Sprint) {
		*was = paceKey{}
		p.sendPace(1, 0)
		return
	}
	if !s.srv.OnGround || !s.cli.OnGround || s.srv.InWater || s.srv.InLava || s.srv.Slowed ||
		s.srv.Sprinting != ji.Sprint || s.srv.Sneaking != ji.Shift || m.use.srv != m.use.cli || len(ji.Solids) > 0 {
		return
	}
	x, y, z := int(mfloor(float64(s.srv.Pos[0]))), float64(s.srv.Pos[1]), int(mfloor(float64(s.srv.Pos[2])))
	c := columnWorld{w, x, z}
	block := func(y float64) paceBlock {
		b := c.Block(x, int(mfloor(y)), z)
		return paceBlock{b.Kind, b.Friction}
	}
	in := s.last
	in.Client, in.Motion, in.Teleport, in.Pistons, in.Solids, in.Jump, in.Ascend, in.AscendBlock = nil, nil, nil, nil, nil, false, false, false
	bat, jat := p.bdsAttributes(), p.javaAttributes()
	keeps := c.keepsOn(y, ji.Shift)
	jat.Speed, jat.MoveEfficiency = float64(p.self.speed), m.gear.efficiency(keeps)
	key := paceKey{in: block(y), under: block(y - 0.1), move: ji.Move, sneak: ji.Shift, use: ji.Using, run: ji.Sprint, slow: in.UseModifier, bds: bat, java: jat}
	if key == m.pace.made {
		return
	}
	ji.Jump = false
	srv, cli := s.srv, s.cli
	srv.Vel[0], srv.Vel[2], cli.Vel[0], cli.Vel[2] = 0, 0, 0, 0
	var start [2][2]float64
	for i := range paceWarm + paceLook {
		if i == paceWarm {
			start = [2][2]float64{{float64(srv.Pos[0]), float64(srv.Pos[2])}, {cli.Pos[0], cli.Pos[2]}}
		}
		srv, cli = bdsphys.Step(srv, &in, &bat, c), javaphys.Step(cli, &ji, &jat, c)
		if !srv.OnGround || !cli.OnGround || srv.Horizontal() || cli.HorizontalHit {
			return
		}
	}
	far, own := math.Hypot(float64(srv.Pos[0])-start[0][0], float64(srv.Pos[2])-start[0][1]), math.Hypot(cli.Pos[0]-start[1][0], cli.Pos[2]-start[1][1])
	m.pace.made = key
	if far < 1e-3 || own < 1e-3 {
		return
	}
	k := far / own
	if math.Abs(k-1) < paceMost {
		k = 1
	}
	if math.Abs(k-m.pace.sent()) > paceMost || keeps != m.pace.keepsSent() {
		p.sendPace(k, keeps)
	}
}

// sendPace sends the client a pace, and a ping behind it that tells when it has it. The field of view goes by the
// walking speed over the one in the abilities, so both change.
func (p *Player) sendPace(k, keeps float64) {
	c := &p.mv.pace
	c.id++
	c.way = append(c.way, paceSent{c.id, k, keeps, p.mv.tick})
	mods := 0
	if p.mv.sprinting {
		mods = sprintModifierAttr
	}
	p.sendAttributesMod("minecraft:movement_speed", mods, []string{"minecraft:movement_speed", "minecraft:movement_efficiency"},
		[]float64{float64(p.self.speed) * k, p.mv.gear.efficiency(keeps)})
	p.sendAbilities(p.self.mode, p.self.mayFly, p.self.flying, p.self.flySpeed)
	w := p.pk()
	w.Int32(c.id)
	p.send(latest.ClientboundPlayPing, w)
	if debugMove {
		p.log.Info("MV pace", "tick", p.mv.tick, "k", k, "keeps", keeps)
	}
}

func init() {
	OnJava(latest.ServerboundPlayPong, func(p *Player, r *wireReader) error {
		id := r.Int32()
		c := &p.mv.pace
		for i, s := range c.way {
			if s.id == id {
				c.off, c.keeps, c.way = s.k-1, s.keeps, c.way[i+1:]
				break
			}
		}
		return r.Err
	})
}
