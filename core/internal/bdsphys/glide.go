package bdsphys

// Gliding on an elytra. The keys do nothing; the look steers.

// glide turns the velocity towards the look, after the move: what it leaves moves the player in the next
// tick. It is the whole of this travel's gravity and drag.
//
// A firework's push lasts State.BoostTicks, which whoever tells the client of the boost sets (a longer
// one replaces a shorter one). It runs out whether the player glides or not.
func (t *tick) glide() {
	boost := t.s.BoostTicks > 0
	if boost {
		t.s.BoostTicks--
	}
	if t.how != travelGlide {
		return
	}
	v := &t.s.Vel
	yaw, pitch := t.in.Yaw, t.in.Pitch
	c, up := cos32(pitch), -sin32(pitch)
	look := Vec3{-sin32(yaw) * c, up, cos32(yaw) * c}
	flat := sqrt(look[0]*look[0] + look[2]*look[2])
	speed := sqrt(v[0]*v[0] + v[2]*v[2]) // before anything below changes it
	lift := c * c

	if v[1] > -0.5 {
		t.s.FallDistance = 1
	}
	g := float32(0.08)
	if t.at.SlowFalling > 0 {
		g = 0.01
	}
	v[1] -= (1 - 0.75*lift) * g
	// Falling is turned into speed ahead.
	if flat > 0 && v[1] < 0 {
		k := -0.1 * v[1] * lift
		v[1] += k
		v[0] += k * look[0] / flat
		v[2] += k * look[2] / flat
	}
	// Looking up turns speed into height.
	if flat > 0 && pitch < 0 {
		k := speed * up * 0.04
		v[1] += 3.2 * k
		v[0] -= k * look[0] / flat
		v[2] -= k * look[2] / flat
	}
	// The speed turns towards the look.
	if flat > 0 {
		v[0] += (look[0]/flat*speed - v[0]) * 0.1
		v[2] += (look[2]/flat*speed - v[2]) * 0.1
	}
	// The rocket pulls the speed half of the way to 1.5 along the look, and 0.1 more.
	if boost {
		for a := range v {
			v[a] += look[a]*0.1 + (look[a]*1.5-v[a])*0.5
		}
	}
	v[0] *= 0.99
	v[1] *= 0.98
	v[2] *= 0.99
}
