package bridge

import (
	"math"

	"github.com/go-gl/mathgl/mgl64"
)

// The input that ends BDS's sprint has its move vector cut to 0.70 (sendInput: cutSprint), so BDS
// accelerates less in that tick than the client did: 0.03 blocks a tick on the ground, 0.065 in all
// until the drag has eaten it. Too little to see, but BDS corrects what stays, and at the next corner
// it decides on which side of the block the player ends up. So the client gives way by as much.

// cutLoss is the speed BDS still lacks from such an input.
type cutLoss struct {
	vel    mgl64.Vec3
	behind mgl64.Vec3 // of the input that was cut: BDS is told in the next one
}

const (
	cutInput   = 0.70
	sneakInput = 0.3 // both games slow a sneaking player's input by this
)

// lostToCut notes what an input with a cut move vector costs. onGround is the ground before the tick.
func (p *Player) lostToCut(delta mgl64.Vec3, onGround bool) {
	m := &p.mv
	a := m.inputAccel().Mul(cutInput - 1)
	drag := airDrag
	if onGround {
		switch p.blockName(m1(m.lastPos, -0.5)) {
		case "ice", "packed_ice", "blue_ice", "frosted_ice", "slime", "honey_block", "soul_sand", "":
			return // another friction: small anyway
		}
		a = a.Mul(groundAccel * p.self.speed / 0.1)
		drag = groundDrag
	}
	a = alongMove(a, delta)
	m.cut = cutLoss{vel: a.Mul(drag), behind: a}
}

// alongMove leaves out the axes a wall stops the player on.
func alongMove(v, delta mgl64.Vec3) mgl64.Vec3 {
	for _, i := range []int{0, 2} {
		if math.Abs(delta[i]) < 1e-6 {
			v[i] = 0
		}
	}
	return v
}

// assistCutSprint moves the client by what BDS did not move after a cut input. assistCollide does it itself while it runs.
func (p *Player) assistCutSprint() {
	m := &p.mv
	c := &m.cut
	if c.vel == (mgl64.Vec3{}) && c.behind == (mgl64.Vec3{}) {
		return
	}
	if m.col.on || p.self.flying || m.gliding || m.held != nil || m.teleported || p.self.sleeping || p.self.dead {
		*c = cutLoss{}
		return
	}
	v := alongMove(c.vel, m.at().Sub(m.lastPos))
	off := c.behind.Add(v)
	drag := airDrag
	if m.wasOnGround {
		drag = groundDrag
	}
	c.behind, c.vel = mgl64.Vec3{}, v.Mul(drag)
	if c.vel.Len() < 0.001 {
		c.vel = mgl64.Vec3{}
	}
	if off != (mgl64.Vec3{}) {
		p.shiftClient(off, mgl64.Vec3{}, relDX|relDY|relDZ)
	}
}
