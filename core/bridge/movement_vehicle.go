package bridge

import (
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"delta/core/internal/bdsphys"
)

// A driven vehicle's corrections. The server names the input it corrects: a Bedrock client puts its vehicle
// there (place, speed, rotation, turning speed, ground) and runs it again over the inputs since. The bridge
// does the same (internal/bdsphys), so the Java client gets the server's vehicle of now and not the one of a
// round trip ago. Boats and horses only: nothing else is simulated.

// vehicleStep is one input of the rider and the vehicle after it.
type vehicleStep struct {
	tick uint64
	in   bdsphys.VehicleInput
	v    bdsphys.Vehicle
}

// vehicleRun is the driven vehicle over the last inputs. It keeps what a correction does not name: a boat's
// paddles, a horse's jump.
type vehicleRun struct {
	horse   bool
	stats   bdsphys.HorseStats
	v       bdsphys.Vehicle
	history [historyLen]vehicleStep
}

// ridePlace is a vehicle's place as the Java client has it.
type ridePlace struct {
	at         mgl64.Vec3
	yaw, pitch float32
}

func (r *vehicleRun) step(v bdsphys.Vehicle, in *bdsphys.VehicleInput, w bdsphys.World) bdsphys.Vehicle {
	if r.horse {
		return bdsphys.StepHorse(v, in, &r.stats, w)
	}
	return bdsphys.StepBoat(v, in, w)
}

func (r *vehicleRun) place(v *bdsphys.Vehicle) ridePlace {
	o := ridePlace{vec3d(v.Pos), v.Yaw, v.Pitch}
	if !r.horse {
		o.yaw -= 90
	}
	return o
}

func init() {
	OnInput(func(p *Player, pk *packet.PlayerAuthInput, flags *protocol.InputFlags) {
		p.recordVehicle(pk, flags.Load(packet.InputFlagJumping))
	})
}

// recordVehicle runs the vehicle over an input and keeps both.
func (p *Player) recordVehicle(pk *packet.PlayerAuthInput, jump bool) {
	ride := &p.ents.ride
	if ride.uniq == 0 || !ride.driving {
		return
	}
	e, ok := p.ents.shown[ride.rid]
	if !ok {
		return
	}
	horse := false
	switch e.bedrock {
	case "minecraft:horse", "minecraft:donkey", "minecraft:mule":
		if horse = true; e.attrSpeed <= 0 || e.attrJump <= 0 {
			return
		}
	default:
		if !ride.boat {
			return
		}
	}
	w := p.moves()
	if w == nil {
		return
	}
	r := ride.run
	if r == nil {
		r = &vehicleRun{horse: horse}
		if horse {
			r.v = bdsphys.NewHorse(vec3f(ride.pos), ride.yaw)
		} else {
			r.v = bdsphys.NewBoat(vec3f(ride.pos), ride.yaw+90)
		}
		ride.run = r
	}
	r.stats = bdsphys.HorseStats{Speed: e.attrSpeed, JumpStrength: e.attrJump}
	in := bdsphys.VehicleInput{Move: pk.MoveVector, Yaw: pk.Yaw, Pitch: pk.Pitch, Jump: jump, Leashed: e.leash != 0}
	r.v = r.step(r.v, &in, w)
	// The place is the client's until the server says otherwise: the blocks looked at are those there.
	r.v.Pos, r.v.Yaw = vec3f(ride.pos), ride.yaw
	if !horse {
		r.v.Yaw += 90
	}
	r.history[pk.Tick%historyLen] = vehicleStep{tick: pk.Tick, in: in, v: r.v}
}

// rerunVehicle puts the vehicle where a correction says it was and runs it over the inputs since. now is where
// that is with the last input sent, then where it is when the client can have it. false: it cannot be run
// from there (another kind of vehicle, an input not kept, blocks not known).
func (p *Player) rerunVehicle(pk *packet.CorrectPlayerMovePrediction, at mgl64.Vec3) (now, then ridePlace, ok bool) {
	r, w, last := p.ents.ride.run, p.moves(), p.mv.tick
	if r == nil || w == nil || pk.Tick == 0 || pk.Tick > last || last-pk.Tick >= historyLen {
		return
	}
	for t := pk.Tick; t <= last; t++ {
		if r.history[t%historyLen].tick != t {
			return
		}
	}
	first := &r.history[pk.Tick%historyLen]
	v := first.v
	v.Pos, v.Vel, v.OnGround = vec3f(at), bdsphys.Vec3(pk.Delta), pk.OnGround
	v.Pitch, v.Yaw = pk.Rotation[0], pk.Rotation[1]
	if turning, known := pk.VehicleAngularVelocity.Value(); known {
		v.YawVel = turning
	}
	first.v = v
	w.unknown = false
	for t := pk.Tick + 1; t <= last; t++ {
		e := &r.history[t%historyLen]
		v = r.step(v, &e.in, w)
		e.v = v
	}
	r.v, now = v, r.place(&v)
	in := r.history[last%historyLen].in
	for range p.mv.lagTicks() {
		v = r.step(v, &in, w)
	}
	return now, r.place(&v), !w.unknown
}
