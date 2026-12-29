package bdsphys

// senseWater sets InWater, HeadInWater and InLava and adds the push of a flow to the velocity.
func (t *tick) senseWater() {}

// swimUp is the held jump key in a liquid; true when it was used up there.
func (t *tick) swimUp() bool { return false }

// swimControl: a swimming player's vertical velocity follows the look; the sneak key sinks in water.
func (t *tick) swimControl() {}

// waterSpeed and lavaSpeed set t.speed.
func (t *tick) waterSpeed() {}
func (t *tick) lavaSpeed()  {}

// waterDrag and lavaDrag slow the velocity on all axes after the move, before gravity.
func (t *tick) waterDrag() {}
func (t *tick) lavaDrag()  {}

func (t *tick) waterGravity() {}
func (t *tick) lavaGravity()  {}

// climbOut lifts a player who swims against a wall with a free place above it.
func (t *tick) climbOut() {}
