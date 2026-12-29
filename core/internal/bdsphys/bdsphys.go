// Package bdsphys computes where a Bedrock server puts a player: the state after a tick from the state
// before it, the player's input and the blocks around. It knows nothing of the bridge.
//
// Everything is float32, as in the game: the server compares positions closely enough for that to matter.
package bdsphys

import "math"

// Vec3 is x, y, z.
type Vec3 [3]float32

// Box is min x, y, z, max x, y, z in the world.
type Box [6]float32

// Kind says what a block does to a player beside its boxes and its friction.
type Kind uint8

const (
	KindNone Kind = iota
	KindLadder
	KindVine // every vine a player climbs, cave, twisting and weeping vines too
	KindScaffolding
	KindPowderSnow
	KindWeb
	KindBerryBush
	KindHoney
	KindSlime
	KindBed
	KindSoulSand
	KindBubbleUp
	KindBubbleDown
)

// Liquid is what stands in a block, waterlogged blocks included.
type Liquid uint8

const (
	LiquidNone Liquid = iota
	LiquidWater
	LiquidLava
)

// Block is what the movement needs of a block.
type Block struct {
	Kind Kind
	// Boxes are the collision boxes inside the block, 0 to 1 (fences go to 1.5). Of the kinds whose
	// boxes depend on the player (scaffolding, powder snow) they are left empty: see dynamicBoxes.
	Boxes []Box
	// Friction is 0 for the usual 0.6.
	Friction float32
	Liquid   Liquid
	// Depth is the liquid's own depth value: 0 a source, 1 to 7 flowing, 8 and more falling.
	Depth uint8
	// Solid blocks stop a liquid's flow.
	Solid bool
	// Air is true for a block with nothing in it.
	Air bool
	// ScaffoldStability is a scaffolding's distance to its support.
	ScaffoldStability uint8
	// Closed is the side of a stair or shelf no liquid passes: 1 east, 2 west, 3 south, 4 north, 0 none.
	Closed uint8
	// Stair blocks close one more side in an inner corner.
	Stair bool
}

// World gives the blocks. A chunk that is not there gives Air.
type World interface {
	Block(x, y, z int) Block
}

// Input is one tick of the player's input.
type Input struct {
	// Move is the wish to move before any sneaking factor: x left, y forward, each -1 to 1.
	Move       [2]float32
	Yaw, Pitch float32 // degrees
	Jump       bool    // the jump key is held
	Sneak      bool    // the sneak key is held
	SprintDown bool    // and the sprint key
	// The changes the client announces, applied by the server before the movement.
	StartSprint, StopSprint, StartSneak, StopSneak bool
	StartSwim, StopSwim, StartFly, StopFly         bool
	StartCrawl, StopCrawl                          bool
	// Ascend and Descend are the fly and scaffolding keys (jump and sneak on a keyboard).
	Ascend, Descend bool
	// The slow ones: down slow is what flies down like a Java client does.
	AscendSlow, DescendSlow bool
	// AscendBlock and DescendBlock are the client's "wants to go up/down in a block" flags.
	AscendBlock, DescendBlock bool

	// Motion is a velocity the server set since the last tick (knockback and the like).
	Motion *Vec3
	// Teleport is a place the server moved the player to since the last tick (feet).
	Teleport *Vec3

	// UseModifier is the movement modifier of the item in use, 0 when none is (UseDefault for most items).
	UseModifier float32
	// Riptide is the level of a trident let go of with Riptide on it, in the tick it launches the player.
	Riptide uint8

	// Pistons are the piston steps of this tick near the player.
	Pistons []Piston
	// Solids are boxes in the world that are no blocks: boats, shulkers, blocks on the move.
	Solids []Box
	// NearSolid: one of an entity is within two blocks of the player. The client's place counts for more then.
	NearSolid bool

	// Client is where the client says it is after this tick (feet), nil when it says nothing. The server
	// walks there itself when it is close: see accept.
	Client *Vec3
	// CollidedXZ and CollidedY: the client says its own move met something.
	CollidedXZ, CollidedY bool
}

// Attributes are the values of the player that change rarely. Default gives those of a plain player.
type Attributes struct {
	Speed           float32 // the movement attribute without the sprint boost, effects included
	UnderwaterSpeed float32
	LavaSpeed       float32
	FlySpeed        float32
	VerticalFly     float32
	StepHeight      float32

	// Effect levels, 0 without the effect, 1 for level I.
	JumpBoost, Levitation, SlowFalling uint8

	DepthStrider, SwiftSneak, SoulSpeed uint8
	LeatherBoots                        bool
	Weaving                             bool // webs hold less
	NoClip                              bool
	Creative                            bool // stops faster in flight
	DolphinBoost                        bool // swimming goes twice as fast
	Elytra                              bool // worn, and not worn out

	FrictionModifier, AirDragModifier, Bounciness float32
}

// Default are the attributes of a walking player with nothing on.
func Default() Attributes {
	return Attributes{Speed: 0.1, UnderwaterSpeed: 0.02, LavaSpeed: 0.02, FlySpeed: 0.05, VerticalFly: 1,
		StepHeight: 0.5625, FrictionModifier: 1, AirDragModifier: 1}
}

// State is what the server keeps of a player from tick to tick.
type State struct {
	Pos Vec3 // the middle of the feet
	Vel Vec3

	Width, Height float32

	OnGround             bool
	CollidedX, CollidedZ bool // the last move was stopped on that axis
	CollidedY            bool
	Sneaking, Sprinting  bool
	Swimming, Crawling   bool
	Flying, Gliding      bool
	WasJump              bool // the jump key was held in the tick before
	GlideTicks           int
	FallDistance         float32
	JumpDelay            int     // ticks until a held jump key jumps again
	SwimAmount           float32 // 0 upright to 1 swimming, while the pose changes

	InWater, HeadInWater, InLava bool

	// Stepped: the last move went up a step.
	Stepped bool

	// Slowed: a block such as a web touched at the end of the last tick multiplies this tick's move.
	Slowed bool
	Slow   Vec3

	// What the end of the last tick found around the player, for climbing.
	InScaffolding, OnScaffolding bool
	// CanAscend: the block the player is in lets it up; CanDescend: the one below lets it down.
	CanAscend, CanDescend          bool
	DescendScaffolding, WallClimbs bool

	// BoostTicks is how long a firework still pushes a gliding player.
	BoostTicks int
	// Spin counts the ticks of a Riptide launch, 0 outside of one.
	Spin int

	// Credit is how much of the client's differences the server still takes over, NoAccept for how many
	// ticks it takes none.
	Credit   float32
	NoAccept int

	// Stuck counts the ticks the player has been inside of a block, up to 2.
	Stuck uint8

	// body is the box as the last move left it. Pos follows from it; a changed Pos makes a new one.
	body Box

	// Bounced is the part of the velocity the last tick's bounce gave.
	Bounced Vec3

	// SwiftReady: the sneak factor has the Swift Sneak level.
	SwiftReady bool
}

// Horizontal reports whether the last move was stopped sideways.
func (s *State) Horizontal() bool { return s.CollidedX || s.CollidedZ }

// Box is the player's box.
func (s *State) Box() Box {
	if s.body.feet() == s.Pos && abs(s.body[4]-s.body[1]-s.Height) < 1e-3 && abs(s.body[3]-s.body[0]-s.Width) < 1e-3 {
		return s.body
	}
	r := s.Width / 2
	return Box{s.Pos[0] - r, s.Pos[1], s.Pos[2] - r, s.Pos[0] + r, s.Pos[1] + s.Height, s.Pos[2] + r}
}

type travel uint8

const (
	travelGround travel = iota
	travelAir
	travelWater
	travelLava
	travelGlide
	travelFly
)

// tick is one tick at work: what the parts read and change. s is the new state while it is made.
type tick struct {
	s   *State
	in  *Input
	at  *Attributes
	w   World
	how travel

	sneaked  bool    // the player sneaked before this tick
	local    Vec3    // the wish to move: x left, z forward, sneaking and the like applied; y up
	speed    float32 // of the acceleration along local
	friction float32 // of the block stood on, 1 in the air
	yBefore  float32 // the feet before the move

	start  Box  // the box before the move
	wanted Vec3 // the move asked for, before slowing, sneaking and collision
	asked  Vec3 // the same after slowing and sneaking: a move that differs from it met something
	move   Vec3 // the move as it stands
	velIn  Vec3 // the velocity the move was made with, before a collision stopped it

	end   Box     // the box after the move
	room  float32 // how far a block the player is inside of may push it out
	stuck bool

	crawled   bool
	noGravity bool // climbing: no gravity and no vertical drag this tick
	boxes     []Box
}

// Step gives the state after one tick.
func Step(s State, in *Input, at *Attributes, w World) State {
	t := &tick{s: &s, in: in, at: at, w: w, sneaked: s.Sneaking, crawled: s.Crawling}
	if in.Teleport != nil { // the server drops the input after a teleport
		s.Pos, s.Vel, s.NoAccept = *in.Teleport, Vec3{}, acceptWait
		t.receive()
		t.senseWater()
		t.toggles()
		t.wish()
		t.flyKeys()
		t.scaffoldKeys()
		t.sinkKey()
		t.jump()
		t.swimControl()
		t.climbFlags()
		return s
	}
	t.receive()    // forces: teleports and velocities from the server
	t.senseWater() // water: in water, head in water, the push of a flow
	t.riptide(in.Riptide, &s.Spin)
	t.toggles() // forces: sprinting, sneaking, swimming, flying, the size of the box
	t.pistons(in.Pistons)
	t.wish() // forces: the move wished, sneaking factor
	t.useSlow(in.UseModifier)
	t.flyKeys()      // forces: up and down while flying
	t.scaffoldKeys() // climb: up and down in scaffolding
	t.sinkKey()
	t.jump()        // lead: jumping; calls water's swimUp
	t.swimControl() // water: swimming where the player looks, the sink key
	t.yBefore = s.Pos[1]
	t.how = t.travelType()
	t.speedOf()
	t.climbHold() // climb: the slowest fall and holding on before the move
	t.accelerate()
	if s.Flying && s.OnGround && s.Vel[1] == 0 {
		s.Vel[1] = lift
	}

	t.glide() // forces

	t.start, t.wanted, t.move = s.Box(), s.Vel, s.Vel
	t.slowMove() // blocks: webs and the like
	if l := t.move[0]*t.move[0] + t.move[1]*t.move[1] + t.move[2]*t.move[2]; l > 256 {
		l = sqrt(l)
		for a := range t.move {
			t.move[a] = t.move[a] / l * 16
		}
	}
	t.gather() // the boxes the move can meet, dynamicBoxes included
	t.sneakEdge()
	t.collide()
	t.accept() // the client's own place, when it is close
	t.finish() // the new place, the ground, what the collision stops
	t.bounce() // blocks: slime, beds

	t.climbUp() // climb: 0.2 up against a ladder and the like
	switch t.how {
	case travelWater:
		t.waterDrag()
	case travelLava:
		t.lavaDrag()
	}
	t.levitate() // forces
	t.gravity()
	t.dragY()
	t.dragXZ()
	t.climbOut() // water: up at a wall on the way out of a liquid

	t.insideBlocks() // blocks: what the blocks touched do to the next tick
	t.climbFlags()   // climb: scaffolding and powder snow around the player
	t.pull()         // the client's place, however far
	return s
}

// The game takes some sines from a table of 65536 steps to the turn.
var sines = func() (t [65536]float32) {
	for i := range t {
		t[i] = float32(math.Sin(float64(i) * 2 * math.Pi / 65536))
	}
	return
}()

func tableSin(rad float32) float32 { return sines[uint16(int32(rad*10430.378))] }
func tableCos(rad float32) float32 { return sines[uint16(int32(rad*10430.378+16384))] }

func floor(v float32) int       { return int(math.Floor(float64(v))) }
func sin32(deg float32) float32 { return float32(math.Sin(float64(deg) * math.Pi / 180)) }
func cos32(deg float32) float32 { return float32(math.Cos(float64(deg) * math.Pi / 180)) }

// shift moves a box.
func (b Box) shift(v Vec3) Box {
	return Box{b[0] + v[0], b[1] + v[1], b[2] + v[2], b[3] + v[0], b[4] + v[1], b[5] + v[2]}
}

// feet is the middle of the box's bottom.
func (b Box) feet() Vec3 { return Vec3{(b[0] + b[3]) * 0.5, b[1], (b[2] + b[5]) * 0.5} }

// overlaps reports whether two boxes share space; touching sides do not count.
func (b Box) overlaps(o Box) bool {
	return b[0] < o[3] && o[0] < b[3] && b[1] < o[4] && o[1] < b[4] && b[2] < o[5] && o[2] < b[5]
}

// around calls f for every block the box reaches into, x first, then y, then z.
func (t *tick) around(b Box, f func(x, y, z int, bl Block) bool) {
	for x := floor(b[0]); x <= floor(b[3]); x++ {
		for y := floor(b[1]); y <= floor(b[4]); y++ {
			for z := floor(b[2]); z <= floor(b[5]); z++ {
				if !f(x, y, z, t.w.Block(x, y, z)) {
					return
				}
			}
		}
	}
}
