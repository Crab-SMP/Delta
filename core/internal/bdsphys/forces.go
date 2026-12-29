package bdsphys

// receive takes a teleport and a velocity from the server.
func (t *tick) receive() {
	if t.in.Teleport != nil {
		t.s.Pos = *t.in.Teleport
	}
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
	set(&s.Gliding, in.StartGlide, in.StopGlide)
	set(&s.Crawling, in.StartCrawl, in.StopCrawl)
	s.Width, s.Height = 0.6, 1.8
	switch {
	case s.Swimming || s.Gliding || s.Crawling:
		s.Height = 0.6
	case s.Sneaking:
		s.Height = 1.49
	}
}

// wish sets t.local.
func (t *tick) wish() {
	m := t.in.Move
	if l := sqrt(m[0]*m[0] + m[1]*m[1]); l > 1 {
		m[0], m[1] = m[0]/l, m[1]/l
	}
	if (t.sneaked || t.s.Crawling) && !t.s.Swimming && !t.s.Flying {
		m[0], m[1] = m[0]*0.3, m[1]*0.3
	}
	t.local = Vec3{m[0], 0, m[1]}
}

// jumpSpeed is the velocity a jump from the ground starts with.
func (t *tick) jumpSpeed() float32 { return 0.42 + 0.1*float32(t.at.JumpBoost) }

// flyKeys: up and down while flying.
func (t *tick) flyKeys() {}

// flySpeed sets t.speed while flying.
func (t *tick) flySpeed() { t.speed = t.at.FlySpeed }

// levitate is the levitation effect, before gravity.
func (t *tick) levitate() {}

// glide is the elytra, after everything else.
func (t *tick) glide() {}
