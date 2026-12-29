package bdsphys

// Climbing: ladders and vines, scaffolding and powder snow. Speeds are blocks per tick.
const (
	climbRise    = float32(0.2)  // up a ladder, pushing against it or jumping
	climbFall    = float32(0.2)  // the fastest way down it
	scaffoldPace = float32(0.15) // up and down in scaffolding
	deepSnowFall = float32(2.5)  // a longer fall is caught by powder snow without boots
)

var (
	cubeBoxes     = []Box{{0, 0, 0, 1, 1, 1}}
	deepSnowBoxes = []Box{{0, 0, 0, 1, 0.9, 1}}
)

// climbable reports whether the player is on something to climb. Only the block at the middle of the
// feet counts.
func (t *tick) climbable() bool {
	s := t.s
	if s.WallClimbs {
		return true
	}
	switch t.w.Block(floor(s.Pos[0]), floor(s.Pos[1]), floor(s.Pos[2])).Kind {
	case KindLadder, KindVine:
		return true
	case KindPowderSnow:
		return t.at.LeatherBoots
	}
	return false
}

// scaffoldKeys: sneaking sinks through scaffolding (and powder snow) under the feet, before the jump.
func (t *tick) scaffoldKeys() {
	s := t.s
	s.DescendScaffolding = (t.in.Sneak || t.in.DescendBlock) && s.CanDescend
	if s.DescendScaffolding {
		s.Vel[1] = -scaffoldPace
		s.FallDistance = 0
	}
}

// climbJump is the jump key in scaffolding and on a climbable block. It replaces every other jump and
// reports whether it did.
func (t *tick) climbJump() bool {
	s := t.s
	if (s.InScaffolding || s.CanAscend) && !s.DescendScaffolding {
		s.Vel[1] = scaffoldPace
		s.JumpDelay = 10
		return true
	}
	if t.climbable() {
		s.Vel[1] = climbRise
		return true
	}
	return false
}

// climbHold limits the fall on a climbable block and holds a sneaking player, before the acceleration.
// The speed sideways is not limited.
func (t *tick) climbHold() {
	if t.how != travelGround && t.how != travelAir || !t.climbable() {
		return
	}
	s := t.s
	s.FallDistance = 0
	s.Vel[1] = max(s.Vel[1], -climbFall)
	if !t.in.Sneak || s.Vel[1] >= 0 {
		return
	}
	// Ladders and vines hold a sneaking player; powder snow does not.
	switch t.w.Block(floor(s.Pos[0]), floor(s.Pos[1]), floor(s.Pos[2])).Kind {
	case KindLadder, KindVine:
		s.Vel[1] = 0
	}
}

// climbUp lifts a player who pushes against a climbable block, after the move. It sets t.noGravity when
// gravity and drag leave this tick's velocity alone.
func (t *tick) climbUp() {
	if t.how != travelGround && t.how != travelAir || !t.s.Horizontal() || !t.climbable() {
		return
	}
	t.s.Vel[1] = climbRise
	t.noGravity = true
}

// climbFlags sets the scaffolding and powder snow fields of the state, at the end of the tick:
// InScaffolding and OnScaffolding for scaffolding at the feet and one block under them, CanAscend
// and CanDescend for a block there that can be gone up or down in (powder snow or scaffolding).
func (t *tick) climbFlags() {
	s := t.s
	b := s.Box()
	feet, under := floor(b[1]), floor(b[1]-1)
	scaffolding := func(_, _, _ int, bl Block) bool { return bl.Kind == KindScaffolding }
	_, s.InScaffolding = t.layer(b, feet, scaffolding)
	_, s.OnScaffolding = t.layer(b, under, scaffolding)
	_, s.CanAscend = t.layer(b, feet, t.passable)
	below, on := t.layer(b, under, t.passable)
	s.CanDescend = on
	if (s.InScaffolding || s.OnScaffolding || s.CanAscend || s.CanDescend) && below != KindPowderSnow {
		s.FallDistance = 0
	}
}

// passable reports whether the player can go up and down in the block: powder snow with leather boots,
// or scaffolding that does not have air or water under it.
func (t *tick) passable(x, y, z int, b Block) bool {
	switch b.Kind {
	case KindPowderSnow:
		return t.at.LeatherBoots
	case KindScaffolding:
		u := t.w.Block(x, y-1, z)
		return !u.Air && !(u.Liquid == LiquidWater && u.Kind == KindNone)
	}
	return false
}

// layer finds the first block at height y that match accepts, among those the box reaches into
// sideways.
func (t *tick) layer(b Box, y int, match func(x, y, z int, bl Block) bool) (kind Kind, ok bool) {
	b[1], b[4] = float32(y), float32(y)
	t.around(b, func(x, y, z int, bl Block) bool {
		if match(x, y, z, bl) {
			kind, ok = bl.Kind, true
		}
		return !ok
	})
	return kind, ok
}

// climbBoxes gives the boxes scaffolding and powder snow have for this player, judged by where the
// player is before the move.
func (t *tick) climbBoxes(x, y, z int, b Block) []Box {
	if t.s.DescendScaffolding {
		return nil
	}
	p, top := t.start, float32(y+1)
	switch b.Kind {
	case KindScaffolding:
		// A floor for whoever is above it and over it, nothing for anyone else. A block about to fall
		// (stability 7) has none.
		over := p[3] > float32(x) && float32(x+1) > p[0] && p[5] > float32(z) && float32(z+1) > p[2]
		if b.ScaffoldStability != 7 && p[1] >= top-1e-6 && over {
			return cubeBoxes
		}
	case KindPowderSnow:
		if top-tiny > p[1] {
			return nil
		}
		if t.s.FallDistance > deepSnowFall {
			return deepSnowBoxes
		}
		if t.at.LeatherBoots {
			return cubeBoxes
		}
	}
	return nil
}
