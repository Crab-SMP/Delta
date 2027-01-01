package bdsphys

import (
	"math"
	"testing"
)

func TestLeadDrag(t *testing.T) {
	at := Default()
	s := State{Vel: Vec3{2e-7, 0, 1e-7}}
	k := &tick{s: &s, at: &at, how: travelGround, friction: 0.6}
	k.dragXZ()
	// What counts is the speed before the drag.
	if s.Vel[0] == 0 || s.Vel[2] != 0 {
		t.Errorf("small speeds after the drag: %v", s.Vel)
	}
	at.FrictionModifier = 5
	s.Vel = Vec3{1, 0, 1}
	k.dragXZ()
	if s.Vel[0] != 0 || s.Vel[2] != 0 {
		t.Errorf("a drag above one turned the speed round: %v", s.Vel)
	}
}

func TestLeadSpeedOverAir(t *testing.T) {
	at := Default()
	s := State{Pos: Vec3{0.5, 101, 0.5}, OnGround: true, Sprinting: true}
	k := &tick{s: &s, in: &Input{}, at: &at, w: forcesFloor{}, how: travelGround}
	k.speedOf()
	if k.speed != float32(0.1)*1.3 {
		t.Errorf("speed with no block under the feet: %v", k.speed)
	}
}

func TestLeadTurn(t *testing.T) {
	var s State
	k := &tick{s: &s, in: &Input{Yaw: 37.3}, local: Vec3{1, 0, 1}, speed: 0.13}
	k.accelerate()
	l := float32(0.98)
	m := float32(0.13) / sqrt(l*l+l*l)
	rad := float64(float32(37.3) * 0.017453292)
	sin, cos := float32(math.Sin(rad)), float32(math.Cos(rad))
	x, z := l*m, l*m
	if want := (Vec3{x*cos - sin*z, 0, x*sin + z*cos}); s.Vel != want {
		t.Errorf("speed %v, want %v", s.Vel, want)
	}
}

// Next to a solid entity the client's place sideways is taken through walls, else the wall stops it.
func TestLeadAcceptWalls(t *testing.T) {
	wall := Box{0.85, 100, 0, 2, 102, 1}
	client := Vec3{0.59, 100, 0.5}
	for _, near := range []bool{false, true} {
		s := forcesStanding()
		s.Credit = 0.5
		s = forcesRun(s, Default(), Input{Client: &client, Solids: []Box{wall}, NearSolid: near})
		want := float32(0.55) // the side of the wall less half the width
		if near {
			want = 0.59
		}
		forcesNear(t, "x", s.Pos[0], want)
	}
}
