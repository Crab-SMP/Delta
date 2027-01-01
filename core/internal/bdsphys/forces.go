package bdsphys

import "math"

// What changes a player's motion from outside the plain step: the server's own pushes and teleports, the
// client's toggles, flying, levitation and the elytra.

// receive takes a teleport and a velocity from the server.
//
// A teleport leaves no speed; whether the player is on the ground is kept. The server does not move its
// player with the first input after it: the caller leaves Step out for that one.
func (t *tick) receive() {
	if t.in.Teleport != nil {
		t.s.Pos, t.s.Vel = *t.in.Teleport, Vec3{}
		t.s.FallDistance = 0
		// This input is not travelled, but a firework's time runs on.
		t.s.BoostTicks = max(t.s.BoostTicks-1, 0)
	}
	// Knockback, explosions and the like replace the velocity, and the tick then goes as any other.
	if t.in.Motion != nil {
		t.s.Vel = *t.in.Motion
	}
}

// toggles applies what the client announces and sets the size of the box.
func (t *tick) toggles() {
	s, in := t.s, t.in
	set := func(v *bool, on, off bool) {
		if on {
			*v = true
		}
		if off {
			*v = false
		}
	}
	set(&s.Sprinting, in.StartSprint, in.StopSprint)
	set(&s.Sneaking, in.StartSneak, in.StopSneak)
	set(&s.Swimming, in.StartSwim, in.StopSwim)
	set(&s.Flying, in.StartFly, in.StopFly)
	set(&s.Crawling, in.StartCrawl, in.StopCrawl)
	// In water with jump held the server ends a sprint; with the head under, swimming starts first. Out of it
	// the sprint starts again by itself.
	// Using an item that slows ends a sprint too, when it slows enough, and none starts until its end. An item
	// with a modifier of 1 does neither.
	using := in.UseModifier != 0 && in.UseModifier != 1
	if using && in.UseModifier*in.UseModifier < 0.7071 || s.InWater && !s.HeadInWater && in.Jump && !s.Swimming {
		s.Sprinting = false
	} else if !using && in.SprintDown && !s.Sprinting && !in.StopSprint && !in.Sneak && in.Move[1] >= 0.7071 {
		s.Sprinting = true
	}
	t.wings()
	s.Width, s.Height = 0.6, 1.8
	switch {
	case s.Swimming || s.Gliding || s.Crawling || s.Spin > 0:
		s.Height = 0.6
	case s.Sneaking:
		s.Height = 1.49
	}
}

// wish sets t.local.
func (t *tick) wish() {
	s := t.s
	// The level reaches the factor two ticks after the sneaking or crawling.
	ready := s.SwiftReady
	s.SwiftReady = t.sneaked || t.crawled
	if s.Gliding && !s.InWater && !s.InLava && !s.Flying {
		t.local = Vec3{} // the keys do nothing on an elytra
		return
	}
	m := t.in.Move
	if l := sqrt(m[0]*m[0] + m[1]*m[1]); l > 1 {
		m[0], m[1] = m[0]/l, m[1]/l
	}
	// The slowing starts with the key and ends a tick after it: it looks at the sneaking of the tick before
	// and at the keys.
	if (t.sneaked || t.in.Sneak || t.in.Descend || s.Crawling) && !s.Swimming && !s.Flying && !s.InWater {
		k := float32(0.3)
		if ready {
			k = min(k+0.15*float32(t.at.SwiftSneak), 1)
		}
		m[0], m[1] = m[0]*k, m[1]*k
	}
	t.local = Vec3{m[0], 0, m[1]}
	// The server ends a sprint itself when the wish, as slowed, is not mostly ahead: so a sneaking player's
	// ends at once. Swimming has its own rule.
	if !s.Swimming && (m[1] <= 0 || m[0]*m[0]+m[1]*m[1] < 0.4999 || abs(m[0]) > 0.7072) {
		s.Sprinting = false
	}
}

// jumpSpeed is the velocity a jump from the ground starts with.
func (t *tick) jumpSpeed() float32 {
	v := 0.42 + 0.1*float32(t.at.JumpBoost)
	p := t.s.Pos
	x, y, z := floor(p[0]), floor(p[1]), floor(p[2])
	if t.w.Block(x, y, z).Kind == KindHoney || float32(y) == p[1] && t.w.Block(x, y-1, z).Kind == KindHoney {
		v *= 0.6
	}
	return v
}

// flyKeys: up and down while flying.
func (t *tick) flyKeys() {
	if !t.s.Flying {
		return
	}
	in := t.in
	if in.Ascend && in.Descend {
		t.s.Vel[1] = 0
		return
	}
	if t.at.Creative && t.idle() && !in.Ascend && !in.AscendSlow && !in.Descend && !in.DescendSlow {
		t.s.Vel[1] *= 0.375
	}
	var v float32 // the keys held add up
	if in.Ascend {
		v += 0.15
	}
	if in.AscendSlow {
		v += 0.05
	}
	if in.Descend {
		v -= 0.22
	}
	if in.DescendSlow {
		v -= 0.15
	}
	t.s.Vel[1] += v * t.at.VerticalFly
}

// flySpeed sets t.speed while flying, and the drag of a flyer that wishes to go nowhere.
func (t *tick) flySpeed() {
	t.speed = t.at.FlySpeed
	if t.s.Sprinting {
		t.speed *= 2
	}
	if t.s.OnGround { // after a step up made while sinking, or right on top of a block
		_, t.friction = t.under()
	}
	// Without the move keys the speed dies faster: by this factor on top of the friction, which is the block's on
	// the ground and 1 in the air.
	if t.idle() {
		k := float32(0.75)
		if t.at.Creative {
			k = 0.375
		}
		t.friction *= k
	}
}

// lift takes a flying player that rests on a block off the ground: the smallest speed there is.
const lift = math.SmallestNonzeroFloat32

// idle: there is no wish to go anywhere sideways.
func (t *tick) idle() bool { return abs(t.in.Move[0]) < 0.01 && abs(t.in.Move[1]) < 0.01 }

// levitate is the levitation effect, in the place of gravity.
func (t *tick) levitate() {
	if t.at.Levitation == 0 {
		return
	}
	t.s.Vel[1] = t.s.Vel[1]*0.8 + 0.01*float32(t.at.Levitation)
	t.s.FallDistance = 0
}
