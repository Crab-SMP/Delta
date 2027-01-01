// Package javaphys moves a Java client's own player by one tick, the way the client does it. The bridge uses
// it to know where the client will be when something it is sent arrives.
package javaphys

import (
	"math"

	"delta/core/internal/bdsphys"
)

// Vec3 is x, y, z.
type Vec3 [3]float64

// Box is min x, y, z, max x, y, z.
type Box [6]float64

// Block is a block as the client has it. Of the embedded one Boxes and Friction are the server's.
type Block struct {
	bdsphys.Block
	Shape []Box // the client's collision boxes, 0 to 1 (1.5 for fences)
}

// World gives the client's blocks.
type World interface {
	JavaBlock(x, y, z int) Block
}

// Input is what the keys and the look are in a tick.
type Input struct {
	Move       [2]float64 // left and forward, -1, 0 or 1 each
	Yaw, Pitch float32
	Jump       bool
	Shift      bool
	Sprint     bool
	Using      bool    // an item is being used
	UseSpeed   float64 // and what that slows by, as its stack says (0: 0.2)
	Solids     []Box // boxes in the world that are no blocks: boats, shulkers
}

// Attributes change rarely.
type Attributes struct {
	Speed, FlySpeed, StepHeight, Gravity float64
	SneakSpeed, WaterEfficiency          float64
	JumpBoost, Levitation, SlowFalling   int
	Creative, DolphinBoost, Boots        bool
	MoveEfficiency                       float64 // 0 to 1: how much of a block's slowing is left out
	HopKey                               bool    // 26.4: only a player that jumps or swims hops out of a liquid
}

// Default are those of a plain player.
func Default() Attributes {
	return Attributes{Speed: 0.1, FlySpeed: 0.05, StepHeight: 0.5625, Gravity: 0.08, SneakSpeed: 0.3}
}

// State is the client's player between two ticks.
type State struct {
	Pos, Vel         Vec3
	OnGround         bool
	HorizontalHit    bool
	Flying, Gliding  bool
	Swimming, Crouch bool
	LastShift        bool
	JumpDelay        int
	Stuck            Vec3    // the slowing of a web and the like for the next move; zero for none
	BoostTicks       int     // a firework's
	Support          *[3]int // the block stood on
	Pose             Pose    // how tall it is: the move of a tick is made with the box of the tick before
	InSnow           bool    // was in powder snow
	Fall             float64 // blocks fallen
}

const (
	half   = 0.3
	eps    = 1e-7
	toRad  = math.Pi / 180
	inputF = 0.98
)

// Pose is how tall the player is.
type Pose uint8

const (
	Standing Pose = iota
	Crouching
	Lying
)

func (p Pose) height() float64 { return [...]float64{1.8, 1.5, 0.6}[p] }

func (p Pose) eyes() float64 { return [...]float64{1.62, 1.27, 0.4}[p] }

func (s *State) height() float64 { return s.Pose.height() }

func (s *State) box() Box {
	p := s.Pos
	return Box{p[0] - half, p[1], p[2] - half, p[0] + half, p[1] + s.height(), p[2] + half}
}

func (b Box) move(v Vec3) Box {
	return Box{b[0] + v[0], b[1] + v[1], b[2] + v[2], b[3] + v[0], b[4] + v[1], b[5] + v[2]}
}

func (b Box) grow(d float64) Box {
	return Box{b[0] - d, b[1] - d, b[2] - d, b[3] + d, b[4] + d, b[5] + d}
}

func (b Box) hits(o Box) bool {
	return b[0] < o[3]-eps && b[3] > o[0]+eps && b[1] < o[4]-eps && b[4] > o[1]+eps && b[2] < o[5]-eps && b[5] > o[2]+eps
}

type tick struct {
	s  *State
	in *Input
	at *Attributes
	w  World
}

// Step gives the state after one tick.
func Step(s State, in *Input, at *Attributes, w World) State {
	t := &tick{&s, in, at, w}
	t.run()
	return s
}

func (t *tick) block(x, y, z float64) Block {
	return t.w.JavaBlock(int(math.Floor(x)), int(math.Floor(y)), int(math.Floor(z)))
}

func (t *tick) run() {
	s, in := t.s, t.in
	water, flow := t.liquid(bdsphys.LiquidWater, s.Pos)
	lava, burn := t.liquid(bdsphys.LiquidLava, s.Pos)
	if water > 0 && !s.Flying {
		s.Vel = s.Vel.add(flow)
	}
	if lava > 0 && !s.Flying {
		s.Vel = s.Vel.add(burn)
	}
	s.Swimming = water > 0 && in.Sprint && !s.Flying && (s.Swimming || t.eyesInWater() && t.block(s.Pos[0], s.Pos[1], s.Pos[2]).Liquid == bdsphys.LiquidWater)
	if water > 0 || lava > 0 {
		s.Fall = 0
	}
	// The client crouches by the shift key of the tick before, and where it cannot stand.
	s.Crouch, s.LastShift = !s.Flying && !s.Swimming && t.fits(Crouching) && (s.LastShift || !t.fits(Standing)), in.Shift
	// Speeds too small to see are dropped.
	if s.Vel[0]*s.Vel[0]+s.Vel[2]*s.Vel[2] < 9e-6 {
		s.Vel[0], s.Vel[2] = 0, 0
	}
	if math.Abs(s.Vel[1]) < 0.003 {
		s.Vel[1] = 0
	}
	if water > 0 && in.Shift && !s.Flying {
		s.Vel[1] -= 0.04
	}
	if s.Flying {
		if in.Jump {
			s.Vel[1] += 3 * t.at.FlySpeed
		}
		if in.Shift {
			s.Vel[1] -= 3 * t.at.FlySpeed
		}
	}
	if s.JumpDelay > 0 {
		s.JumpDelay--
	}
	switch {
	case !in.Jump || s.Flying:
		s.JumpDelay = 0
	case water > 0 && (!s.OnGround || water > 0.4), lava > 0 && (!s.OnGround || lava > 0.4):
		s.Vel[1] += 0.04
	case (s.OnGround || water > 0 && water <= 0.4) && s.JumpDelay == 0:
		t.jump()
		s.JumpDelay = 10
	}
	f, l := in.Move[1], in.Move[0]
	if n := math.Hypot(f, l); n > 1 {
		f, l = f/n, l/n
	}
	f, l = f*inputF, l*inputF
	if in.Using {
		k := in.UseSpeed
		if k == 0 {
			k = 0.2
		}
		f, l = f*k, l*k
	}
	if s.Crouch || s.Pose == Lying && water <= 0 && !s.Gliding { // or crawls
		f, l = f*t.at.SneakSpeed, l*t.at.SneakSpeed
	}
	if f != 0 && l != 0 { // a diagonal is stretched to the edge of the square again, up to 1
		n := math.Hypot(f, l)
		k := math.Hypot(1, math.Min(math.Abs(f), math.Abs(l))/math.Max(math.Abs(f), math.Abs(l)))
		n = math.Min(n*k, 1) / n
		f, l = f*n, l*n
	}
	switch {
	case s.Flying:
		y := s.Vel[1]
		t.travelAir(f, l)
		s.Vel[1] = y * 0.6
	case water > 0:
		t.travelWater(f, l)
	case lava > 0:
		t.travelLava(f, l, lava)
	case s.Gliding && !t.onLadder():
		t.glide()
	default:
		s.Gliding = false
		t.travelAir(f, l)
	}
	t.inside()
	if s.OnGround || s.Flying {
		s.Fall = 0
	}
	t.pose()
}

func (t *tick) fits(p Pose) bool {
	o := *t.s
	o.Pose = p
	return len(t.boxes(o.box().grow(-eps))) == 0
}

// pose sets how tall the player is from now on: what it wants if it fits, else what does.
func (t *tick) pose() {
	s := t.s
	want := Standing
	switch {
	case s.Swimming || s.Gliding:
		want = Lying
	case t.in.Shift && !s.Flying:
		want = Crouching
	}
	if want == Lying || t.fits(want) {
		s.Pose = want
	} else if t.fits(Crouching) {
		s.Pose = Crouching
	} else if t.fits(Lying) {
		s.Pose = Lying
	}
}

func (v Vec3) add(o Vec3) Vec3 { return Vec3{v[0] + o[0], v[1] + o[1], v[2] + o[2]} }

func (t *tick) jump() {
	s := t.s
	k := 1.0
	if t.block(s.Pos[0], s.Pos[1], s.Pos[2]).Kind == bdsphys.KindHoney || t.under().Kind == bdsphys.KindHoney {
		k = 0.5
	}
	s.Vel[1] = math.Max(0.42*k+0.1*float64(t.at.JumpBoost), s.Vel[1])
	if t.in.Sprint {
		sin, cos := sincos(t.in.Yaw)
		s.Vel[0] -= sin * 0.2
		s.Vel[2] += cos * 0.2
	}
}

// under is the block that slows and slides: half a block below the feet.
func (t *tick) under() Block { return t.below(0.500001) }

func (t *tick) below(d float64) Block {
	p := t.s.Pos
	if o := t.s.Support; o != nil {
		return t.w.JavaBlock(o[0], int(math.Floor(p[1]-d)), o[2])
	}
	return t.block(p[0], p[1]-d, p[2])
}

// support finds the block the player stands on: of those touched the one whose middle is nearest. When none is
// it looks again where the player came from.
func (t *tick) support(moved Vec3) {
	s := t.s
	s.Support = nil
	if !s.OnGround {
		return
	}
	b := s.box()
	b[4], b[1] = b[1], b[1]-1e-6
	if s.Support = t.standsOn(b); s.Support == nil {
		s.Support = t.standsOn(b.move(Vec3{-moved[0], 0, -moved[2]}))
	}
}

func (t *tick) standsOn(b Box) (on *[3]int) {
	p := t.s.Pos
	best := math.Inf(1)
	low := b
	low[1] -= 0.5
	t.each(low, func(x, y, z int, bl Block) {
		at := Vec3{float64(x), float64(y), float64(z)}
		for _, o := range t.shape(bl, y) {
			if o = o.move(at); o[0] < b[3] && o[3] > b[0] && o[1] < b[4] && o[4] > b[1] && o[2] < b[5] && o[5] > b[2] {
				dx, dy, dz := at[0]+0.5-p[0], at[1]+0.5-p[1], at[2]+0.5-p[2]
				if d := dx*dx + dy*dy + dz*dz; d < best {
					best, on = d, &[3]int{x, y, z}
				}
				return
			}
		}
	})
	return on
}

// sincos is as coarse as the client's: a turn has 65536 steps.
func sincos(deg float32) (sin, cos float64) {
	const steps = 65536 / (2 * math.Pi)
	return math.Sincos(math.Round(float64(deg)*toRad*steps) / steps)
}

func (t *tick) push(f, l, k float64) {
	sin, cos := sincos(t.in.Yaw)
	t.s.Vel[0] += (l*cos - f*sin) * k
	t.s.Vel[2] += (f*cos + l*sin) * k
}

func (t *tick) travelAir(f, l float64) {
	s := t.s
	fr := 1.0
	if s.OnGround {
		fr = 0.6
		if b := t.under(); b.Friction != 0 && b.Kind != bdsphys.KindHoney { // honey is as rough as stone there
			fr = math.Round(float64(b.Friction)*1000) / 1000
		}
	}
	k := 0.02
	switch {
	case s.Flying:
		k = t.at.FlySpeed
		if t.in.Sprint {
			k *= 2
		}
	case s.OnGround:
		k = t.speed()
		if fr > 0.6 {
			k *= 0.21600002 / (fr * fr * fr)
		}
	case t.in.Sprint:
		k = 0.026
	}
	t.push(f, l, k)
	at := t.block(s.Pos[0], s.Pos[1], s.Pos[2])
	climb := climbs(at.Kind) && !s.Flying
	if climb {
		s.Vel[0], s.Vel[2] = clamp(s.Vel[0], 0.15), clamp(s.Vel[2], 0.15)
		s.Vel[1] = math.Max(s.Vel[1], -0.15)
		if s.Vel[1] < 0 && t.in.Shift && at.Kind != bdsphys.KindScaffolding {
			s.Vel[1] = 0
		}
	}
	t.move()
	at = t.block(s.Pos[0], s.Pos[1], s.Pos[2])
	if (s.HorizontalHit || t.in.Jump) && !s.Flying && (climbs(at.Kind) || s.InSnow && t.at.Boots) {
		s.Vel[1] = 0.2
	}
	switch {
	case t.at.Levitation > 0:
		s.Vel[1] += (0.05*float64(t.at.Levitation) - s.Vel[1]) * 0.2
	case t.at.SlowFalling > 0 && s.Vel[1] <= 0:
		s.Vel[1] -= math.Min(0.01, t.at.Gravity)
	default:
		s.Vel[1] -= t.at.Gravity
	}
	fr *= 0.91
	s.Vel = Vec3{s.Vel[0] * fr, s.Vel[1] * 0.98, s.Vel[2] * fr}
}

// speed is the walking speed.
func (t *tick) speed() float64 {
	if t.in.Sprint {
		return t.at.Speed * 1.3
	}
	return t.at.Speed
}

func climbs(k bdsphys.Kind) bool {
	return k == bdsphys.KindLadder || k == bdsphys.KindVine || k == bdsphys.KindScaffolding
}

func clamp(v, m float64) float64 { return math.Max(-m, math.Min(m, v)) }

func (t *tick) travelWater(f, l float64) {
	s := t.s
	falling := s.Vel[1] <= 0
	y := s.Pos[1]
	if s.Swimming {
		look := -math.Sin(float64(t.in.Pitch) * toRad)
		k := 0.06
		if look < -0.2 {
			k = 0.085
		}
		if look <= 0 || t.in.Jump || t.block(s.Pos[0], s.Pos[1]+0.9, s.Pos[2]).Liquid == bdsphys.LiquidWater {
			s.Vel[1] += (look - s.Vel[1]) * k
		}
	}
	h := 0.8
	if t.in.Sprint {
		h = 0.9
	}
	speed := 0.02
	if e := t.at.WaterEfficiency; e > 0 {
		if !s.OnGround {
			e *= 0.5
		}
		h, speed = h+(0.546-h)*e, speed+(t.speed()-speed)*e
	}
	if t.at.DolphinBoost {
		h = 0.96
	}
	t.push(f, l, speed)
	t.move()
	if s.HorizontalHit && climbs(t.block(s.Pos[0], s.Pos[1], s.Pos[2]).Kind) {
		s.Vel[1] = 0.2
	}
	s.Vel = Vec3{s.Vel[0] * h, s.Vel[1] * 0.8, s.Vel[2] * h}
	t.sink(falling)
	t.climbOut(y)
}

func (t *tick) sink(falling bool) {
	s := t.s
	if t.in.Sprint {
		return
	}
	if falling && math.Abs(s.Vel[1]-0.005) >= 0.003 && math.Abs(s.Vel[1]-t.at.Gravity/16) < 0.003 {
		s.Vel[1] = -0.003
	} else {
		s.Vel[1] -= t.at.Gravity / 16
	}
}

// climbOut: at a wall with room above the liquid the player hops.
func (t *tick) climbOut(y float64) {
	s := t.s
	if !s.HorizontalHit || t.at.HopKey && !t.in.Jump && !s.Swimming {
		return
	}
	b := s.box().move(Vec3{s.Vel[0], s.Vel[1] + 0.6 - s.Pos[1] + y, s.Vel[2]})
	if len(t.boxes(b)) == 0 && !t.wet(b) {
		s.Vel[1] = 0.3
	}
}

func (t *tick) travelLava(f, l, depth float64) {
	s := t.s
	falling := s.Vel[1] <= 0
	y := s.Pos[1]
	t.push(f, l, 0.02)
	t.move()
	if depth <= 0.4 {
		s.Vel = Vec3{s.Vel[0] * 0.5, s.Vel[1] * 0.8, s.Vel[2] * 0.5}
		t.sink(falling)
	} else {
		s.Vel = Vec3{s.Vel[0] * 0.5, s.Vel[1] * 0.5, s.Vel[2] * 0.5}
	}
	s.Vel[1] -= t.at.Gravity / 4
	t.climbOut(y)
}

// onLadder: vines do not stop a glide, ladders do.
func (t *tick) onLadder() bool {
	p := t.s.Pos
	k := t.block(p[0], p[1], p[2]).Kind
	return k == bdsphys.KindLadder || k == bdsphys.KindScaffolding
}

func (t *tick) glide() {
	s := t.s
	pitch := float64(t.in.Pitch) * toRad
	sin, cos := math.Sincos(float64(t.in.Yaw) * toRad)
	look := Vec3{-sin * math.Cos(pitch), -math.Sin(pitch), cos * math.Cos(pitch)}
	if s.BoostTicks > 0 {
		s.BoostTicks--
		for i := range s.Vel {
			s.Vel[i] += look[i]*0.1 + (look[i]*1.5-s.Vel[i])*0.5
		}
	}
	flat := math.Hypot(look[0], look[2])
	speed := math.Hypot(s.Vel[0], s.Vel[2])
	lift := math.Cos(pitch) * math.Cos(pitch)
	g := t.at.Gravity
	if t.at.SlowFalling > 0 && s.Vel[1] <= 0 {
		g = 0.01
	}
	s.Vel[1] += g * (-1 + lift*0.75)
	if s.Vel[1] < 0 && flat > 0 {
		d := s.Vel[1] * -0.1 * lift
		s.Vel = s.Vel.add(Vec3{look[0] * d / flat, d, look[2] * d / flat})
	}
	if pitch < 0 && flat > 0 {
		d := speed * -math.Sin(pitch) * 0.04
		s.Vel = s.Vel.add(Vec3{-look[0] * d / flat, d * 3.2, -look[2] * d / flat})
	}
	if flat > 0 {
		s.Vel[0] += (look[0]/flat*speed - s.Vel[0]) * 0.1
		s.Vel[2] += (look[2]/flat*speed - s.Vel[2]) * 0.1
	}
	s.Vel = Vec3{s.Vel[0] * 0.99, s.Vel[1] * 0.98, s.Vel[2] * 0.99}
	t.move()
	if s.OnGround {
		s.Gliding = false
	}
}
