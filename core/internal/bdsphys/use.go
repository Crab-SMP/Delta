package bdsphys

// What a used item does to a player's motion, and the respawn.

// UseDefault is the movement modifier of an item that has none of its own.
const UseDefault float32 = 0.35

// useSlow scales the wished move while an item is used, by the square of the item's movement
// modifier. It comes after the sneaking factor. modifier is 0 when nothing is used and 1 for an
// item that does not slow.
func (t *tick) useSlow(modifier float32) {
	if modifier == 0 {
		return
	}
	k := modifier * modifier
	t.local[0], t.local[2] = t.local[0]*k, t.local[2]*k
}

const (
	spinLast   = 20 // the tick of a spin attack that ends it
	spinGround = 6  // the first tick of it the ground can end it
)

// riptide runs a spin attack: level above 0 starts one in this tick, spin counts its ticks and is
// 0 outside of it. While it is above 0 the box is as flat as when swimming.
func (t *tick) riptide(level uint8, spin *int) {
	s := t.s
	if level > 0 {
		v := riptideImpulse(level, t.in.Yaw, t.in.Pitch)
		if s.OnGround {
			// Against the gravity of this tick.
			if s.InWater && !s.HeadInWater {
				v[1] = v[1] / 0.8 * 0.98
			} else {
				v[1] += 0.08
			}
		}
		s.Vel[0], s.Vel[1], s.Vel[2] = s.Vel[0]+v[0], s.Vel[1]+v[1], s.Vel[2]+v[2]
		*spin = 0
	} else if *spin == 0 {
		return
	}
	// The wall and the ground are those of the last move.
	n := *spin + 1
	if s.CollidedX || s.CollidedZ || n >= spinLast || n >= spinGround && s.OnGround {
		*spin = 0
		return
	}
	*spin = n
}

// riptideImpulse is the velocity a riptide trident adds, along the look.
func riptideImpulse(level uint8, yaw, pitch float32) Vec3 {
	k := (float32(level) + 1) * 0.25 * 3
	c := cos32(pitch)
	return Vec3{-sin32(yaw) * c * k, -sin32(pitch) * k, cos32(yaw) * c * k}
}

// Respawned is the player as it is after coming back at a place: at rest, nothing fallen. The
// ground flag, the client's credit and the pause stay.
func Respawned(s State, at Vec3) State {
	s.Pos, s.Vel, s.Bounced = at, Vec3{}, Vec3{}
	s.FallDistance, s.Gliding, s.BoostTicks = 0, false, 0
	s.Spin = 0
	return s
}
