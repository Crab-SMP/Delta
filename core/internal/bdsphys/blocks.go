package bdsphys

// slowMove applies the slowing of the blocks touched last tick to t.move and to the velocity.
func (t *tick) slowMove() {}

// bounce gives back velocity after a landing on slime or a bed. t.velIn is the velocity before the landing.
func (t *tick) bounce() {}

// insideBlocks is what the blocks touched after the move do: webs, bushes, powder snow (Slowed, Slow),
// honey, bubble columns.
func (t *tick) insideBlocks() {}

// dynamicBoxes gives a block's boxes for this player, in the block.
func (t *tick) dynamicBoxes(x, y, z int, b Block) []Box {
	if b.Kind == KindScaffolding || b.Kind == KindPowderSnow {
		return t.climbBoxes(x, y, z, b)
	}
	return b.Boxes
}
