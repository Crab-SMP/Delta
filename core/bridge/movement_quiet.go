package bridge

import "github.com/go-gl/mathgl/mgl64"

// The Java client sends its position only when it is another one than it last sent by itself; its answer
// to a teleport does not count as that (LocalPlayer.sendPosition). Moved back a little at a wall it walks
// up to the wall again in the same tick, is where it was before and says nothing, for up to 20 ticks.
// clientTick finds out which of the two places it is at.

// quietMove is what the client last said by itself.
type quietMove struct {
	said  mgl64.Vec3
	known bool
}

func (q *quietMove) moved(pos mgl64.Vec3, reply bool) {
	if !reply {
		*q = quietMove{said: pos, known: true}
	}
}
