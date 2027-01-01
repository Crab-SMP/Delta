package bdsphys

// Where the client says it is, the server takes over a part of that: small sideways differences and larger
// ones upwards are simply walked, as long as a credit lasts that fills up again tick by tick.

const (
	creditGain = 0.035
	creditMost = 0.5
	acceptLow  = 0.05 // smaller differences on an axis are left to the pull
	acceptUp   = 0.43 // only upwards
	acceptSide = 0.1  // along x and z each
	acceptWait = 20   // ticks without it after a teleport or a velocity from the server

	// The same next to a boat, a shulker and the like.
	nearGain = 0.1
	nearMost = 1
	nearUp   = 1
	nearSide = 0.75
)

// accept moves the player on towards the client's place, after the collision and the step up.
func (t *tick) accept() {
	s, in := t.s, t.in
	if in.Motion != nil {
		s.NoAccept = acceptWait
	}
	if s.NoAccept > 0 {
		s.NoAccept--
		return
	}
	gain, most, up, side := float32(creditGain), float32(creditMost), float32(acceptUp), float32(acceptSide)
	if in.NearSolid {
		gain, most, up, side = nearGain, nearMost, nearUp, nearSide
	}
	left := s.Credit
	defer func() { s.Credit = min(left+gain, most) }()
	if in.Client == nil || left < acceptLow {
		return
	}
	var d Vec3
	at := t.end.feet()
	take := func(a int, most float32) {
		v := in.Client[a] - at[a]
		if l := abs(v); l > acceptLow && l < min(most, left) && (a != 1 || v > 0) {
			d[a], left = v, left-l
		}
	}
	take(1, up)
	take(0, side)
	take(2, side)
	if d == (Vec3{}) {
		return
	}
	// The blocks still stop it, but none pushes the player out. Next to a boat or a shulker only up and down is
	// stopped: sideways the player takes the client's place through anything.
	room, stuck := t.room, t.stuck
	t.room = 0
	boxes := t.reach(d)
	b, up1 := t.run(t.end, boxes, Vec3{0, d[1], 0})
	if in.NearSolid {
		boxes = nil
	}
	b, m := t.run(b, boxes, Vec3{d[0], 0, 0}, Vec3{0, 0, d[2]})
	m[1] += up1[1]
	t.room, t.stuck = room, stuck
	t.end = b
	for a := range d {
		t.move[a] += m[a]
		// A client that met something itself leaves the wish as it was, and so the collision.
		if a == 1 && !in.CollidedY || a != 1 && !in.CollidedXZ {
			t.asked[a] += d[a]
		}
		if abs(t.move[a]-t.asked[a]) <= 1e-4 {
			t.move[a] = t.asked[a]
		}
	}
}

// pull turns the player a little towards the client's place for the next move.
func (t *tick) pull() {
	if t.in.Client == nil {
		return
	}
	d := *t.in.Client
	var l float32
	for a := range d {
		d[a] -= t.s.Pos[a]
		l += d[a] * d[a]
	}
	if l <= 1e-7 {
		return
	}
	k := min(sqrt(l), 0.005) / sqrt(l)
	for a := range d {
		t.s.Vel[a] += d[a] * k
	}
}
