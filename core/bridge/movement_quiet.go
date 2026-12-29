package bridge

import "github.com/go-gl/mathgl/mgl64"

// The Java client sends its position only when it is another one than it last sent by itself; its answer
// to a teleport does not count as that (LocalPlayer.sendPosition). Moved back a little at a wall it walks
// up to the wall again in the same tick, is where it was before and says nothing, for up to 20 ticks.

// quietMove is what the client last said by itself, and its answer to a teleport since.
type quietMove struct {
	said, answer mgl64.Vec3
	known, open  bool // said is known; answer has come since
}

// quietMax is how far a client walks in the tick of a teleport, with room to spare.
const quietMax = 0.7

func (q *quietMove) moved(pos mgl64.Vec3, reply bool) {
	if reply {
		q.answer, q.open = pos, true
		return
	}
	*q = quietMove{said: pos, known: true}
}

// quietBack puts a client that answered a teleport and then said nothing where it is: where it was before.
func (p *Player) quietBack() {
	m := &p.mv
	q := &m.quiet
	if !q.open {
		return
	}
	q.open = false
	if !q.known || p.self.flying || q.said.Sub(q.answer).Len() > quietMax { // in flight: movement_fly.go
		return
	}
	var flags byte
	if m.onGround {
		flags |= 1
	}
	if m.hCollision {
		flags |= 2
	}
	at := q.said
	p.clientMove(&at, nil, flags)
}
