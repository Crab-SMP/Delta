package bridge

import "github.com/go-gl/mathgl/mgl64"

// jumpKeyLifts reports whether the player is in something other than water in which the jump key
// pulls it up without a jump: there BDS needs the key while the player sinks too.
func (p *Player) jumpKeyLifts(pos mgl64.Vec3) bool {
	if p.world == nil || p.rem == nil {
		return false
	}
	for _, at := range []mgl64.Vec3{pos, p.mv.lastPos, m1(pos, 1)} {
		if up, _ := p.climbSpeed(at); up > 0 {
			return true
		}
		switch p.blockName(at) {
		case "lava", "flowing_lava", "powder_snow":
			return true
		}
	}
	return false
}
