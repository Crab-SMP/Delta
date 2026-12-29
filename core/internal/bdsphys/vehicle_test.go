package bdsphys

import "testing"

var vehicleWater = Block{Liquid: LiquidWater}

// vehiclePool is water from 0 to 1 on the stone floor.
func vehiclePool() blocksWorld { return blocksWorld{}.fill(-4, 0, -4, 4, 0, 80, vehicleWater) }

func TestVehicleBoatPaddles(t *testing.T) {
	w := vehiclePool()
	v := NewBoat(Vec3{0.5, 0.6, 0.5}, 90) // facing south
	in := &VehicleInput{Move: [2]float32{0, 1}}

	v = StepBoat(v, in, w)
	blocksNear(t, "first stroke", v.Pos[2]-0.5, 0.0825*0.9)
	z := v.Pos[2]
	v = StepBoat(v, in, w)
	blocksNear(t, "second tick", v.Pos[2]-z, (0.07425*0.9+0.07975)*0.9)
	blocksNear(t, "no turning", v.Yaw, 90)

	for range 60 {
		v = StepBoat(v, in, w)
	}
	if v.Submerged != 0 || v.Pos[1] < 0.4 || v.Pos[1] > 0.8 {
		t.Errorf("not afloat: y %v, submerged %v", v.Pos[1], v.Submerged)
	}
}

func TestVehicleBoatTurns(t *testing.T) {
	v := NewBoat(Vec3{0.5, 0.6, 0.5}, 90)
	v = StepBoat(v, &VehicleInput{Move: [2]float32{1, 0}}, vehiclePool()) // the left key
	blocksNear(t, "yaw", v.Yaw, 90-0.04125*3*1.6*10*0.9)
}

func TestVehicleBoatDryAir(t *testing.T) {
	v := NewBoat(Vec3{0.5, 3, 0.5}, 90)
	v = StepBoat(v, &VehicleInput{Move: [2]float32{0, 1}}, blocksWorld{})
	blocksNear(t, "no push", v.Vel[2], 0)
	blocksNear(t, "falls", v.Vel[1], -0.0392)
}

func TestVehicleHorseWalks(t *testing.T) {
	w := blocksWorld{}
	h := &HorseStats{Speed: 0.2, JumpStrength: 0.7}
	v := NewHorse(Vec3{0.5, 0, 0.5}, 0)
	v.OnGround = true

	s := StepHorse(v, &VehicleInput{Move: [2]float32{0, 1}}, h, w)
	blocksNear(t, "first move", s.Pos[2]-0.5, 0.2)
	blocksNear(t, "after drag", s.Vel[2], 0.2*0.546)

	s = StepHorse(v, &VehicleInput{Move: [2]float32{0, -1}}, h, w)
	blocksNear(t, "backwards", s.Pos[2]-0.5, -0.05)

	s = StepHorse(v, &VehicleInput{Yaw: 90}, h, w)
	blocksNear(t, "turning", s.Yaw, 90*0.18*0.7)
}

func TestVehicleHorseStepsUp(t *testing.T) {
	w := blocksWorld{}.fill(-1, 0, 3, 1, 0, 9, Block{Boxes: blocksFull})
	v := NewHorse(Vec3{0.5, 0, 0.5}, 0)
	v.OnGround = true
	in := &VehicleInput{Move: [2]float32{0, 1}}
	for range 20 {
		v = StepHorse(v, in, &HorseStats{Speed: 0.2}, w)
	}
	blocksNear(t, "on the block", v.Pos[1], 1)
}

func TestVehicleHorseJumps(t *testing.T) {
	w := blocksWorld{}
	h := &HorseStats{Speed: 0.2, JumpStrength: 0.7}
	v := NewHorse(Vec3{0.5, 0, 0.5}, 0)
	v.OnGround = true
	for range 6 {
		v = StepHorse(v, &VehicleInput{Jump: true}, h, w)
	}
	blocksNear(t, "held", v.Pos[1], 0)
	v = StepHorse(v, &VehicleInput{}, h, w)
	blocksNear(t, "launch", v.Pos[1], 0.7*(50*0.4/90+0.4))
	if !v.Leaping {
		t.Error("not leaping")
	}
	for range 40 {
		v = StepHorse(v, &VehicleInput{}, h, w)
	}
	if v.Leaping || !v.OnGround {
		t.Errorf("not landed: %v", v.Pos[1])
	}
}
