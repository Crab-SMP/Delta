package bdsphys

// scaffoldKeys: up and down in scaffolding (and powder snow), before the jump.
func (t *tick) scaffoldKeys() {}

// climbHold limits the fall on a climbable block and holds a sneaking player, before the acceleration.
func (t *tick) climbHold() {}

// climbUp lifts a player who pushes against a climbable block, after the move. It sets t.noGravity when
// gravity and drag leave this tick's velocity alone.
func (t *tick) climbUp() {}

// climbFlags sets the scaffolding and powder snow fields of the state, at the end of the tick.
func (t *tick) climbFlags() {}

// climbBoxes gives the boxes scaffolding and powder snow have for this player.
func (t *tick) climbBoxes(x, y, z int, b Block) []Box { return nil }
