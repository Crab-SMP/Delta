package bdsphys

const tiny = 1.1920929e-07

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// jump: the jump key, on the ground and in liquids.
func (t *tick) jump() {
	s := t.s
	if s.JumpDelay > 0 {
		s.JumpDelay--
	}
	if !t.in.Jump {
		s.JumpDelay = 0
		return
	}
	if s.Flying {
		return
	}
	if t.climbJump() {
		return
	}
	if t.swimUp() || !s.OnGround || s.JumpDelay > 0 {
		return
	}
	s.JumpDelay = 10
	v := t.jumpSpeed()
	if v > s.Vel[1] {
		s.Vel[1] = v
	}
	if s.Sprinting {
		rad := t.in.Yaw * 0.017453292
		s.Vel[0] -= tableSin(rad) * 0.2
		s.Vel[2] += tableCos(rad) * 0.2
	}
}

func (t *tick) travelType() travel {
	switch s := t.s; {
	case s.Flying:
		return travelFly
	case s.InWater:
		return travelWater
	case s.InLava:
		return travelLava
	case s.Gliding:
		return travelGlide
	case s.OnGround:
		return travelGround
	}
	return travelAir
}

// under is the block stood on and its friction.
func (t *tick) under() (Block, float32) {
	b := t.w.Block(floor(t.s.Pos[0]), floor(t.s.Pos[1]-0.1), floor(t.s.Pos[2]))
	if b.Friction == 0 {
		return b, 0.6
	}
	return b, b.Friction
}

func (t *tick) speedOf() {
	t.friction = 1
	switch t.how {
	case travelGround:
		b, f := t.under()
		t.friction = f
		// Slower on a slippery block, so that the speed reached stays about the same.
		if b.Kind == KindSoulSand && t.at.SoulSpeed == 0 {
			f *= 1.225
		}
		k := float32(0.54600006) / (f * 0.91000003)
		t.speed = t.at.Speed * k * k * k
		if t.s.Sprinting {
			t.speed *= 1.3
		}
	case travelAir, travelGlide:
		t.speed = 0.02
		if t.s.Sprinting {
			t.speed = 0.026
		}
	case travelWater:
		t.waterSpeed()
	case travelLava:
		t.lavaSpeed()
	case travelFly:
		t.flySpeed()
	}
}

func (t *tick) accelerate() {
	m := t.local
	m[0], m[2] = m[0]*0.98, m[2]*0.98
	l := m[0]*m[0] + m[1]*m[1] + m[2]*m[2]
	if l < 1e-4 {
		return
	}
	k := t.speed
	if l = sqrt(l); l > 1 {
		k /= l
	}
	sin, cos := sin32(t.in.Yaw), cos32(t.in.Yaw)
	t.s.Vel[0] += (m[0]*cos - m[2]*sin) * k
	t.s.Vel[1] += m[1] * k
	t.s.Vel[2] += (m[0]*sin + m[2]*cos) * k
}

func (t *tick) gravity() {
	switch t.how {
	case travelFly, travelGlide: // they have their own
	case travelWater:
		t.waterGravity()
	case travelLava:
		t.lavaGravity()
	default:
		if t.noGravity || t.at.Levitation > 0 {
			return
		}
		g := float32(0.08)
		if t.at.SlowFalling > 0 && t.s.Vel[1] < 0 {
			g, t.s.FallDistance = 0.01, 0
		}
		t.fall(g)
	}
}

// fall takes the tick's gravity. After a bounce only the part of the tick left after the contact counts.
func (t *tick) fall(g float32) {
	s, d := t.s, abs(t.move[1])
	if abs(s.Bounced[1]) <= tiny || d <= tiny {
		s.Vel[1] -= g
		return
	}
	v := t.velIn[1]
	part := 1 - abs((abs(v)-sqrt((g+g)*d+v*v))/g)
	switch {
	case v > 0:
		s.Vel[1] += part * g
	case v < 0:
		s.Vel[1] -= part * g
	}
}

func (t *tick) dragY() {
	switch t.how {
	case travelFly:
		t.s.Vel[1] *= 0.6
		t.s.FallDistance = 0
	case travelGround, travelAir:
		if !t.noGravity {
			t.s.Vel[1] *= 1 - 0.02*t.at.AirDragModifier
		}
	}
}

func (t *tick) dragXZ() {
	if t.how == travelWater || t.how == travelLava || t.how == travelGlide {
		return
	}
	k := (1 - (1-t.friction)*t.at.FrictionModifier) * (1 - 0.09*t.at.AirDragModifier)
	for _, a := range [2]int{0, 2} {
		if t.s.Vel[a] *= k; abs(t.s.Vel[a]) <= tiny {
			t.s.Vel[a] = 0
		}
	}
}
