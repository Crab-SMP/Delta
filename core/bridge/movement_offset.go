package bridge

import (
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl64"
)

// The position told to BDS is not always the client's own. Where the two games move a player
// differently, the bridge works out BDS's movement (movement_climb.go, _water.go, _blocks.go) and
// moves the client by the small difference each tick. The client gets that step some ticks later,
// when it may have reached a floor or wall already: pushed into a block, it falls through it. So
// near blocks the difference is only told to BDS (lift) and the client gets it when there is room;
// at the block itself both stand in the same place again.
//
// stand is the height by which a block is higher for BDS (chests), edge how far a sneaking player
// hangs over an edge more than BDS lets it.

// at is the feet position BDS is told.
func (m *movement) at() mgl64.Vec3 { return m.pos.Add(m.lift).Add(m.stand).Add(m.edge).Add(m.col.side) }

// shiftClient moves the player by off for BDS, and the client with it as far as there is room. vel is
// the speed the client gets; rel says which parts of it are relative.
func (p *Player) shiftClient(off, vel mgl64.Vec3, rel int32) {
	m := &p.mv
	m.lift = m.lift.Add(off)
	m.liftNew = true
	if rel != relDX|relDY|relDZ {
		p.moveClient(p.takeLift(), vel, rel)
	}
}

// settleLift gives the client what it lags behind BDS, where there is room for it.
func (p *Player) settleLift() {
	m := &p.mv
	if m.held != nil || m.teleported || p.self.flying {
		m.lift = mgl64.Vec3{}
		return
	}
	if m.onGround && !m.liftNew {
		m.lift[1] = 0 // on the same floor
	}
	m.liftNew = false
	if m.lift == (mgl64.Vec3{}) {
		return
	}
	if off := p.takeLift(); off != (mgl64.Vec3{}) {
		p.moveClient(off, mgl64.Vec3{}, relDX|relDY|relDZ)
	}
}

// takeLift takes the parts of lift the client has room for, and keeps the rest out of the blocks.
func (p *Player) takeLift() mgl64.Vec3 {
	m := &p.mv
	lift := m.lift
	m.lift = mgl64.Vec3{}
	var off mgl64.Vec3
	move := m.pos.Sub(m.lastPos)
	lag := max(1, min(m.tpLag, 10)) + 1
	for i := range lift {
		d := lift[i]
		if d == 0 {
			continue
		}
		var probe mgl64.Vec3
		probe[i] = d + math.Copysign(min(math.Abs(move[i])*lag, 1.5)+0.05, d)
		if !p.blocked(probe) {
			off[i] = d
			continue
		}
		if i == 1 {
			m.lift[1] = p.clearStep(d)
		} else {
			var side mgl64.Vec3
			side[i] = d
			m.lift[i] = p.clearSide(side)[i]
		}
	}
	for _, i := range []int{0, 2} {
		p.roundCorner(&off, i, lift[i], move[2-i]*(lag-1))
	}
	return off
}

// roundCorner handles a corner the client went past on one side and BDS on the other: the step along
// axis i has room only once the client is back on the other axis. Until it gets the teleport it walks on
// that way (ahead), so it is set back by as much more; BDS is told its own player's place.
func (p *Player) roundCorner(off *mgl64.Vec3, i int, d, ahead float64) {
	m := &p.mv
	o := 2 - i
	if d == 0 || off[i] != 0 || off[o] == 0 || ahead*off[o] >= 0 {
		return
	}
	pos, lift := m.pos, m.lift
	var back, side mgl64.Vec3
	back[o], side[i] = off[o]-ahead, d
	m.lift = mgl64.Vec3{}
	if p.blocked(back) {
		m.lift = lift
		return
	}
	m.pos[o] += off[o]
	if room := !p.blocked(side); room {
		off[i], off[o] = d, back[o]
		lift[i], lift[o] = 0, lift[o]+ahead
	}
	m.pos, m.lift = pos, lift
}

// blocked reports whether a block is in the way of a step along one axis.
func (p *Player) blocked(step mgl64.Vec3) bool {
	if step[1] != 0 {
		for d := step[1]; d != 0; d -= math.Copysign(min(math.Abs(d), 0.9), d) {
			if p.clearStep(d) != d {
				return true
			}
		}
		return false
	}
	for d := step; d.Len() > 0.01; d = d.Mul(max(0, 1-0.9/d.Len())) {
		if p.clearSide(d) != d {
			return true
		}
	}
	return false
}

// moveClient sends the client a relative teleport and counts it as moved from now on.
func (p *Player) moveClient(off, vel mgl64.Vec3, rel int32) {
	m := &p.mv
	id := p.sendPositionVel(off, vel, 0, 0, relX|relY|relZ|relYaw|relPitch|rel)
	m.pending = append(m.pending, pendingTeleport{id: id, offset: off, tick: m.tick})
	m.pos = m.pos.Add(off)
	p.self.pos = m.pos
}

// standOffset sets stand and edge for this tick.
func (p *Player) standOffset() {
	m := &p.mv
	m.edge = mgl64.Vec3{}
	if p.world == nil || p.rem == nil || p.self.flying || m.held != nil || m.teleported {
		m.stand = mgl64.Vec3{}
		return
	}
	if m.keys&keyShift == 0 {
		m.edgeLate = false
	}
	if !m.onGround {
		// A jump off a chest starts and stays that much higher. Coming down on something else the
		// client gets the height, or it lands a tick before BDS's player and jumps without it.
		if m.stand[1] != 0 && m.pos.Add(m.stand)[1] < m.lastPos[1] && p.overOther() {
			m.lift = m.lift.Add(m.stand)
			m.liftNew = true
			m.stand = mgl64.Vec3{}
		}
		return
	}
	m.stand = mgl64.Vec3{}
	for _, dx := range []float64{0, -playerHalf, playerHalf} {
		for _, dz := range []float64{0, -playerHalf, playerHalf} {
			d := taller(p.blockName(m.pos.Add(mgl64.Vec3{dx, -0.01, dz})), m.pos[1]-math.Floor(m.pos[1]))
			m.stand[1] = max(m.stand[1], d)
		}
	}
	if m.keys&keyShift == 0 {
		return
	}
	if p.stands(m.pos, bdsEdge) || !p.stands(m.pos, 0.3) { // on a block, or on something else (a boat)
		m.edgeLate = false
		return
	}
	// BDS does not let a sneaking player move at all that already hangs out too far: it hears of the
	// sneaking once there is ground under the player again.
	m.edgeLate = m.edgeLate || !m.shiftKey
	if !m.edgeLate {
		const d = 0.3 - bdsEdge + 0.001
		for _, o := range [][2]float64{{d, 0}, {-d, 0}, {0, d}, {0, -d}, {d, d}, {d, -d}, {-d, d}, {-d, -d}} {
			if off := (mgl64.Vec3{o[0], 0, o[1]}); p.stands(m.pos.Add(off), bdsEdge) {
				m.edge = off
				break
			}
		}
	}
}

// bdsEdge is half the width BDS wants ground under when a player sneaks (Java: the whole 0.3).
const bdsEdge = 0.275

// stands reports whether a player with that half width has a block under it.
func (p *Player) stands(pos mgl64.Vec3, half float64) bool {
	for _, dx := range []float64{-half, half} {
		for _, dz := range []float64{-half, half} {
			for _, dy := range []float64{-0.01, -0.5} {
				if p.solidAt(pos.Add(mgl64.Vec3{dx, dy, dz})) {
					return true
				}
			}
		}
	}
	return false
}

// overOther reports whether the player is about to land, and not on a block that is higher on BDS.
func (p *Player) overOther() bool {
	for dy := -0.25; dy > -1.5; dy -= 0.5 {
		found := false
		for _, dx := range []float64{0, -playerHalf, playerHalf} {
			for _, dz := range []float64{0, -playerHalf, playerHalf} {
				at := p.mv.pos.Add(mgl64.Vec3{dx, dy, dz})
				if name := p.blockName(at); taller(name, 0.875) != 0 || taller(name, 0.9375) != 0 {
					return false
				}
				found = found || p.solidAt(at)
			}
		}
		if found {
			return true
		}
	}
	return false
}

// taller is how much higher a block's top is on BDS than the one the Java client stands on (top:
// its height in the block).
func taller(name string, top float64) float64 {
	switch name {
	case "chest", "trapped_chest", "ender_chest":
		if math.Abs(top-0.875) < 1e-4 {
			return 0.95 - 0.875
		}
	case "honey_block":
		if math.Abs(top-0.9375) < 1e-4 {
			return 1 - 0.9375
		}
	}
	return 0
}

// blockName is the name of the block at a position, without its namespace.
func (p *Player) blockName(pos mgl64.Vec3) string {
	i, ok := p.world.Block(blockPosOf(pos))
	if !ok {
		return ""
	}
	return strings.TrimPrefix(p.rem.pal.Name(i), "minecraft:")
}

// clearStep shortens a vertical step so that it does not end in a solid block.
func (p *Player) clearStep(d float64) float64 {
	y := p.mv.at()[1]
	if d > 0 {
		if top := y + 1.8 + d; p.solidUnder(p.mv.at(), top) {
			return max(0, math.Floor(top)-y-1.8)
		}
		return d
	}
	if p.solidUnder(p.mv.at(), y+d) {
		return min(0, math.Floor(y+d)+1-y)
	}
	return d
}

// clearSide leaves out the parts of a horizontal step that would push the player into a block: the
// Java client walks on through a wall it is inside of.
func (p *Player) clearSide(d mgl64.Vec3) mgl64.Vec3 {
	const reach = playerHalf + 0.001
	for _, i := range []int{0, 2} {
		if d[i] == 0 {
			continue
		}
		body := p.mv.at()
		body[1] += d[1]
		if room, known := p.roomBeside(body, i, d[i]); known {
			if !room {
				d[i] = 0
			}
			continue
		}
		edge := p.mv.at()
		edge[i] += d[i] + math.Copysign(reach, d[i])
		o := 2 - i
	cells:
		for _, side := range []float64{-playerHalf, playerHalf} {
			for _, dy := range []float64{0.01, 0.9, 1.79} {
				at := edge
				at[o] += side
				at[1] += dy + d[1]
				if p.solidAt(at) {
					d[i] = 0
					break cells
				}
			}
		}
	}
	return d
}

// playerHalf is half a player's width, a little less so that a wall it stands at does not count.
const playerHalf = 0.299

// solidUnder reports whether the player's box at pos has a solid block at height y.
func (p *Player) solidUnder(pos mgl64.Vec3, y float64) bool {
	for _, dx := range []float64{-playerHalf, playerHalf} {
		for _, dz := range []float64{-playerHalf, playerHalf} {
			if p.solidAt(mgl64.Vec3{pos[0] + dx, y, pos[2] + dz}) {
				return true
			}
		}
	}
	return false
}

// solidAt reports whether a block with a collision box is at a position.
func (p *Player) solidAt(pos mgl64.Vec3) bool {
	if p.world == nil || p.rem == nil {
		return false
	}
	if up, _ := p.climbSpeed(pos); up > 0 {
		return false // ladders have a collision box too, but the player is inside their block
	}
	i, ok := p.world.Block(blockPosOf(pos))
	return ok && p.rem.pal.Solid(i)
}

// m1 is pos moved up by dy.
func m1(pos mgl64.Vec3, dy float64) mgl64.Vec3 { return mgl64.Vec3{pos[0], pos[1] + dy, pos[2]} }

// speedAfter is the speed a player that moved by delta in this tick goes into the next one with. It
// is asked before the ground flags of the tick before are gone.
func (p *Player) speedAfter(delta mgl64.Vec3) mgl64.Vec3 {
	m := &p.mv
	if p.self.flying {
		return mul(delta, p.dragOf(false))
	}
	if p.waterGravityAt(m.lastPos) != waterOut {
		return m.slow(delta, true)
	}
	v := m.slow(delta, false)
	if m.onGround {
		v[1] = -0.08 * 0.98 // landed: what it fell this tick is no speed any more
	}
	if m.wasOnGround {
		v[0], v[2] = delta[0]*groundDrag, delta[2]*groundDrag
	}
	if m.hCollision {
		for _, i := range []int{0, 2} {
			to := m.pos
			if to[i] += math.Copysign(0.01, delta[i]); delta[i] != 0 && p.fits(m.pos) && !p.fits(to) {
				v[i] = 0 // stopped at a block
			}
		}
	}
	return v
}
