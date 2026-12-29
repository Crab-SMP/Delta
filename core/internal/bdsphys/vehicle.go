package bdsphys

// The vehicles a rider's inputs drive on the server: boats and horses. The horse's jump numbers and the
// order of its tick follow Boar (MIT, github.com/opencollab-incubator/Boar), written anew here.

// Vehicle is the server's vehicle under its rider. The State fields are the vehicle's: Pos is the middle
// of the bottom of its box.
type Vehicle struct {
	State
	// Yaw is as Bedrock keeps it: a boat's is the Java one plus 90.
	Yaw, Pitch float32
	// Ticks counts the steps since the rider took over.
	Ticks int

	// A boat's turning speed, its two paddles (the left key works only the second) and their clock.
	YawVel  float32
	Paddles [2]Paddle
	clock   int
	// Submerged counts the ticks a boat has been under water since it last floated. Above 24 the server
	// throws the rider out.
	Submerged int

	// The charge of a horse's jump.
	charge  int
	bar     float32
	jumpKey bool
	// JumpPower waits for the ground, Leaping is set from a jump to the landing.
	JumpPower float32
	Leaping   bool
}

// Paddle is one side of a boat.
type Paddle struct {
	Speed    float32
	rowStart int
}

// VehicleInput is what the rider's input gives the vehicle in one tick.
type VehicleInput struct {
	// Move is the move vector: x left, y forward, each -1 to 1. Any value in between counts.
	Move [2]float32
	// Yaw and Pitch are the rider's look, which a horse turns to.
	Yaw, Pitch float32
	Jump       bool
	// Motion is a velocity the server set since the last tick, Teleport a place it moved the vehicle to.
	Motion, Teleport *Vec3
	// Leashed boats are slowed in dry air.
	Leashed bool
	Solids  []Box
}

// HorseStats are the values of the horse itself.
type HorseStats struct {
	Speed        float32 // the movement attribute
	JumpStrength float32
	JumpBoost    int // level of the effect
}

// BoatOffset is how far above the bottom of its box Bedrock has a boat's position, in packets as well.
const BoatOffset = 0.375

const (
	boatWidth, boatHeight   = 1.4, 0.455
	horseWidth, horseHeight = 1.4, 1.6

	boatWaterFriction = 0.9
	boatLeashFriction = 0.91
	airBlockFriction  = 0.9
	boatSinks         = 24
	boatInside        = 0.5

	paddleForce = 0.01375
	paddleRow   = 10
)

// NewBoat is a boat or chest boat at rest.
func NewBoat(at Vec3, yaw float32) Vehicle {
	v := Vehicle{State: State{Pos: at, Width: boatWidth, Height: boatHeight}, Yaw: yaw, clock: paddleRow}
	v.Paddles[0].rowStart, v.Paddles[1].rowStart = -1, -1
	return v
}

// NewHorse is a grown horse, donkey or mule at rest.
func NewHorse(at Vec3, yaw float32) Vehicle {
	return Vehicle{State: State{Pos: at, Width: horseWidth, Height: horseHeight}, Yaw: yaw}
}

func (v *Vehicle) tick(in *VehicleInput, step float32, w World) *tick {
	return &tick{s: &v.State, in: &Input{Yaw: in.Yaw, Solids: in.Solids}, at: &Attributes{StepHeight: step}, w: w}
}

// received takes a teleport or a velocity of the server's; true when the tick ends with it.
func (v *Vehicle) received(in *VehicleInput) bool {
	if in.Teleport != nil {
		v.Pos, v.Vel, v.YawVel = *in.Teleport, Vec3{}, 0
		return true
	}
	if in.Motion != nil {
		v.Vel = *in.Motion
	}
	return false
}

// flowPush is the push of flowing water or lava on the vehicle's box.
func (t *tick) flowPush() {
	b := t.s.Box()
	water, lava := shrink(b, waterInset), shrink(b, lavaInset)
	t.s.InLava = t.holds(lava, LiquidLava)
	t.s.InWater = !t.s.InLava && t.holds(water, LiquidWater)
	switch {
	case t.s.InLava:
		t.push(lava, LiquidLava, 0.0035)
	case t.s.InWater:
		t.push(water, LiquidWater, 0.014)
	}
}

// drive moves by the velocity, collides and stops what met something.
func (t *tick) drive() {
	s := t.s
	t.yBefore = s.Pos[1]
	t.start, t.wanted, t.move = s.Box(), s.Vel, s.Vel
	t.slowMove()
	t.gather()
	t.collide()
	t.finish()
}

// buoyancy says whether the position is in the floating part of a water block, or fully under water.
func (t *tick) buoyancy(at Vec3) (floats, under bool) {
	x, y, z := floor(at[0]), floor(at[1]), floor(at[2])
	b := t.w.Block(x, y, z)
	if b.Liquid != LiquidWater {
		return false, false
	}
	if t.w.Block(x, y+1, z).Liquid == LiquidWater {
		return false, true
	}
	return at[1] < surface(b, y), false
}

// float is the lift of the water on a boat, after gravity. The waves of the game are left out.
func (t *tick) float(at Vec3) {
	floats, under := t.buoyancy(at)
	if !floats && !under {
		return
	}
	deep := float32(1)
	if floats {
		deep = (1-(at[1]-float32(floor(at[1]))))*0.9 + 0.1
		if deep = max(0, min(deep, 1)); deep == 0 {
			return
		}
	}
	vy := t.s.Vel[1] * 0.7
	t.s.Vel[1] = min((deep-0.1)*0.15, vy+0.05)
}

// boatFriction gives the factor of the tick and whether the paddles push anything.
func (v *Vehicle) boatFriction(t *tick, at Vec3, leashed bool) (float32, bool) {
	floats, under := t.buoyancy(at)
	if floats {
		v.Submerged = 0
		return boatWaterFriction, true
	}
	if under {
		v.Submerged++
		return boatWaterFriction, true
	}
	air := float32(1)
	if leashed {
		air = boatLeashFriction
	}
	x, y, z := floor(at[0]), floor(at[1]), floor(at[2])
	b, below := t.w.Block(x, y, z), t.w.Block(x, y-1, z)
	if b.Liquid == LiquidWater {
		return boatWaterFriction, true
	}
	of := func(b Block) float32 {
		switch {
		case b.Air:
			return airBlockFriction
		case b.Friction == 0:
			return 0.6
		}
		return b.Friction
	}
	if !b.Air {
		if !v.OnGround {
			return air, false
		}
		if len(t.dynamicBoxes(x, y, z, b)) > 0 {
			return of(b), true
		}
		return of(below), true
	}
	if v.OnGround {
		return of(below), true
	}
	if below.Liquid == LiquidWater {
		return boatWaterFriction, true
	}
	return air, false
}

// paddleWish is how hard each paddle is worked for a move vector.
func paddleWish(move [2]float32) [2]float32 {
	x, y := move[0], max(-1, min(move[1], 1))
	strength := sqrt(x*x + y*y)
	if y < 0 {
		x, strength = -x, strength*-0.15
	}
	first, second := float32(1), float32(0)
	if x > 0 {
		first, second = max(0, 1-x), 1
	} else if x > -1 {
		second = x + 1
	}
	return [2]float32{first * strength, second * strength}
}

// row turns the wish into the paddle's speed: a full stroke every ten ticks, a little less in between.
func (p *Paddle) row(wish float32, clock int) float32 {
	switch {
	case wish == 0:
		p.Speed = 0
	case clock-p.rowStart >= paddleRow:
		p.Speed, p.rowStart = wish*3, clock
	default:
		p.Speed = max(0, abs(wish*3)-0.1)
		if wish < 0 {
			p.Speed = -p.Speed
		}
	}
	if p.Speed == 0 {
		p.rowStart = -1
	}
	return p.Speed * paddleForce
}

// StepBoat runs the server's boat for one input of the rider.
func StepBoat(v Vehicle, in *VehicleInput, w World) Vehicle {
	if v.received(in) {
		return v
	}
	t := v.tick(in, 0, w)
	if v.Ticks > 0 {
		t.flowPush()
	}
	v.Ticks++

	at := v.Pos
	at[1] += BoatOffset
	friction, grip := v.boatFriction(t, at, in.Leashed)
	v.Vel[0] *= friction
	v.Vel[2] *= friction
	v.YawVel *= friction

	wish := paddleWish(in.Move)
	var force [2]float32
	for i := range v.Paddles {
		force[i] = v.Paddles[i].row(wish[i], v.clock)
	}
	v.clock++
	if v.Submerged <= boatSinks {
		var thrust, torque float32
		if grip {
			thrust, torque = force[0]+force[1], force[0]*3-force[1]*3
		}
		if v.Vel[0]*v.Vel[0]+v.Vel[2]*v.Vel[2] < 0.01 && torque != 0 {
			thrust, torque = thrust*friction, torque*1.6
		}
		v.YawVel = (torque*10 + v.YawVel) * friction
		v.Yaw += v.YawVel
		v.Vel[0] = (v.Vel[0] + thrust*sin32(90-v.Yaw)) * friction
		v.Vel[2] = (v.Vel[2] + thrust*cos32(90-v.Yaw)) * friction
	}

	t.drive()
	t.boatInside()
	v.Vel[1] = (v.Vel[1] - 0.04) * 0.98
	at = v.Pos
	at[1] += BoatOffset
	t.float(at)
	return v
}

// boatInside is what the blocks around a boat do to it, for the box grown by half a block.
func (t *tick) boatInside() {
	s := t.s
	b := s.Box()
	wet := t.holds(shrink(b, waterInset), LiquidWater)
	for a := range 3 {
		b[a] -= boatInside - insideBy
		b[a+3] += boatInside - insideBy
	}
	t.around(b, func(x, y, z int, bl Block) bool {
		switch bl.Kind {
		case KindWeb:
			t.slow(Vec3{0.25, 0.05, 0.25})
		case KindPowderSnow:
			t.slow(Vec3{0.9, 1.5, 0.9})
		case KindHoney:
			if !wet {
				t.honey(x, y, z)
			}
		case KindBubbleUp, KindBubbleDown:
			if t.w.Block(x, y+1, z).Air {
				break
			}
			if bl.Kind == KindBubbleDown {
				s.Vel[1] = max(-0.3, s.Vel[1]-0.03)
			} else {
				s.Vel[1] = min(0.7, s.Vel[1]+0.06)
			}
		}
		return true
	})
}

func wrapDegrees(a float32) float32 {
	for a >= 180 {
		a -= 360
	}
	for a < -180 {
		a += 360
	}
	return a
}

// turn moves a horse's yaw towards the rider's: faster the closer they are, never under 0.18 of 0.7.
func turn(yaw, to float32) float32 {
	d := wrapDegrees(to - yaw)
	k := max(0.18, (45-min(abs(d), 45))/90)
	return wrapDegrees(yaw + d*(k*0.7))
}

// chargeJump follows the jump key: the bar fills while it is held and a release sets the jump.
func (v *Vehicle) chargeJump(held bool) {
	if v.charge < 0 {
		v.charge++
		if v.charge == 0 {
			v.bar = 0
		}
	}
	switch {
	case !v.jumpKey:
		if held { // a press starts the count again, in the pause too
			v.charge, v.bar = 0, 0
		}
	case held:
		old := v.charge
		v.charge++
		if old < 9 {
			v.bar = float32(v.charge) * 0.1
		} else {
			v.bar = 2/float32(old-8)*0.1 + 0.8
		}
	default:
		v.charge = -10
		if ask := floor(v.bar * 100); ask >= 90 {
			v.JumpPower = 1
		} else if ask >= 0 {
			v.JumpPower = float32(ask)*0.4/90 + 0.4
		}
	}
	v.jumpKey = held
}

// onHoney: honey under a horse takes from its jump and its step.
func (t *tick) onHoney() bool {
	p := t.s.Pos
	x, y, z := floor(p[0]), floor(p[1]), floor(p[2])
	if t.w.Block(x, y, z).Kind == KindHoney {
		return true
	}
	return p[1] <= float32(y) && t.w.Block(x, y-1, z).Kind == KindHoney
}

// StepHorse runs the server's horse for one input of the rider, who has it saddled and steers it.
func StepHorse(v Vehicle, in *VehicleInput, h *HorseStats, w World) Vehicle {
	if v.received(in) {
		return v
	}
	t := v.tick(in, 1.0625, w)
	honey := t.onHoney()
	if honey {
		t.at.StepHeight = 0.5625
	}
	t.flowPush()
	v.Ticks++

	v.Yaw, v.Pitch = turn(v.Yaw, in.Yaw), in.Pitch*0.5
	v.chargeJump(in.Jump)
	forward := in.Move[1]
	if v.JumpPower > 0 && v.OnGround && !v.Leaping {
		k := float32(1)
		if honey {
			k = 0.6
		}
		v.Vel[1] = k*(float32(h.JumpBoost)*0.1) + k*(h.JumpStrength*v.JumpPower)
		if forward > 0 {
			v.Vel[0] -= sin32(v.Yaw) * 0.4 * v.JumpPower
			v.Vel[2] += cos32(v.Yaw) * 0.4 * v.JumpPower
		}
		v.JumpPower, v.Leaping = 0, true
	}

	wet := v.InWater
	drag, speed := float32(0.91), h.Speed*0.1
	switch {
	case wet:
		drag, speed = 0.8, 0.02
	case v.OnGround:
		b, f := t.under()
		drag = f * 0.91
		if b.Kind == KindSoulSand {
			f *= 1.225
		}
		k := float32(0.54600006) / (f * 0.91000003)
		speed = h.Speed * k * k * k
	}
	x, z := in.Move[0]*0.5, forward
	if z <= 0 {
		z *= 0.25
	}
	if l := x*x + z*z; l >= 1e-4 {
		k := speed / max(1, sqrt(l))
		sin, cos := sin32(v.Yaw), cos32(v.Yaw)
		v.Vel[0] += (x*cos - z*sin) * k
		v.Vel[2] += (x*sin + z*cos) * k
	}

	t.drive()
	t.bounce()
	if wet {
		for a := range v.Vel {
			v.Vel[a] *= drag
		}
		v.Vel[1] -= 0.02
		t.how = travelWater
		t.climbOut()
	} else {
		v.Vel[1] = (v.Vel[1] - 0.08) * 0.98
		for _, a := range [2]int{0, 2} {
			if v.Vel[a] *= drag; abs(v.Vel[a]) <= tiny {
				v.Vel[a] = 0
			}
		}
	}
	if v.OnGround && v.Vel[1] <= 0 {
		v.Leaping = false
	}
	t.insideBlocks()
	return v
}
