package bridge

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// TestVehicleCorrectionRunsOn: a correction of an old input moves the client's boat to where the server's is
// now, not where it was then.
func TestVehicleCorrectionRunsOn(t *testing.T) {
	p, _ := blockPlayer(t, floor("water", 0))
	e := &entity{rid: 7, uniq: 7, id: 50, bedrock: "minecraft:boat", t: entityType{yOff: 0.375, kind: entBoat}}
	p.ents.shown[7] = e
	p.ents.ride = rideState{uniq: 7, rid: 7, boat: true, driving: true, set: true, pos: mgl64.Vec3{8, 0.6, 2}}
	p.mv.tpLag = 1
	send := func(tick uint64) {
		p.mv.tick = tick
		p.recordVehicle(&packet.PlayerAuthInput{Tick: tick, MoveVector: mgl32.Vec2{0, 1}}, false)
	}
	for tick := uint64(1); tick <= 10; tick++ {
		send(tick)
	}
	correct := func(tick uint64) {
		p.correction(&packet.CorrectPlayerMovePrediction{PredictionType: packet.PredictionTypeVehicle, Tick: tick,
			Position: mgl32.Vec3{8, 0.6 + 0.375, 3}, Delta: mgl32.Vec3{0, 0, 0.3}, Rotation: mgl32.Vec2{0, 90},
			VehicleAngularVelocity: protocol.Option(float32(0)), OnGround: false})
	}
	correct(6)
	got := p.ents.ride.pos
	if got[2] < 3.8 || got[2] > 5.5 || p.ents.ride.yaw != 0 {
		t.Fatalf("four inputs on from z 3 at 0.3 a tick: %v yaw %v", got, p.ents.ride.yaw)
	}
	// The same word again gives the same place.
	correct(6)
	if again := p.ents.ride.pos; again.Sub(got).Len() > 1e-5 {
		t.Fatalf("again: %v, was %v", again, got)
	}
	// An input that is not kept: the server's place as it is.
	p.ents.ride.run = nil
	correct(6)
	if at := p.ents.ride.pos; at.Sub(mgl64.Vec3{8, 0.6, 3}).Len() > 1e-5 {
		t.Fatal("not kept:", at)
	}
}
