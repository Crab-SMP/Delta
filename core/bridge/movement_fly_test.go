package bridge

import (
	"math"
	"testing"
	"time"

	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
)

// A flying player steps up onto a block in its way, as measured on BDS: at full speed, and a step made
// while sinking costs the next tick the friction of the ground.
func TestStepWhileFlying(t *testing.T) {
	blocks := map[[3]int]string{}
	for x := 8; x < 16; x++ {
		for z := 0; z < 16; z++ {
			blocks[[3]int{x, 66, z}] = "stone"
		}
	}
	p, _ := blockPlayer(t, blocks)
	p.self.flying = true
	in := moveInput{move: [2]float64{0, 1}, yaw: -90, sprint: true}
	for _, c := range []struct {
		name string
		y    float64
		vy   float64
		want []float64 // blocks moved forward in each tick
		up   bool
	}{
		{"sinking", 66.75, -1e-5, []float64{0.8237, 0.8476, 0.5608}, true},
		{"rising", 66.75, stepRise, []float64{0.8237, 0.8476, 0.8693}, true},
		{"too high", 66.40, 0, []float64{0.2, 0.098, 0.098}, false},
	} {
		pos := mgl64.Vec3{7.5, c.y, 8.5}
		f := flightState{known: true, vel: mgl64.Vec3{0.7975 * airDrag, c.vy, 0}}
		for i, want := range c.want {
			to, _, ok := p.stepFlight(pos, &f, in)
			if !ok {
				t.Fatal("blocks not known")
			}
			if i == 0 && f.stepped != c.up {
				t.Fatalf("%s: stepped %v", c.name, f.stepped)
			}
			if got := to[0] - pos[0]; c.up && math.Abs(got-want) > 1e-3 || !c.up && to[0] > 7.7+1e-9 {
				t.Fatalf("%s: tick %d moved %.4f, want %.4f", c.name, i, got, want)
			}
			pos = to
		}
		if c.up && math.Abs(pos[1]-67) > 0.001 {
			t.Fatalf("%s: at height %v", c.name, pos[1])
		}
	}
}

// A Java client that flies over steps and along walls, with what it is sent arriving late and not always
// equally late: what BDS hears stays with BDS's player.
func TestFlightFollowsServer(t *testing.T) {
	blocks := map[[3]int]string{}
	for z := 0; z < 16; z++ {
		for x := 5; x < 8; x++ {
			blocks[[3]int{x, 66, z}] = "stone"
		}
		for x := 9; x < 12; x++ {
			blocks[[3]int{x, 66, z}] = "stone"
			blocks[[3]int{x, 67, z}] = "stone"
		}
	}
	// Powder snow right behind the step, which the player reaches with the teleport still on its way.
	snow := map[[3]int]string{}
	for z := 0; z < 16; z++ {
		snow[[3]int{5, 66, z}] = "stone"
		for x := 6; x < 9; x++ {
			for y := 67; y < 71; y++ {
				snow[[3]int{x, y, z}] = "powder_snow"
			}
		}
	}
	for _, lag := range []int{1, 2, 4} {
		for _, sprint := range []bool{false, true} {
			if worst, sent := flyAlong(t, snow, lag, -90, sprint, false); worst > 0.05 || sent > 5 {
				t.Errorf("snow, lag %d sprint %v: %.3f blocks off, %d teleports", lag, sprint, worst, sent)
			}
		}
	}
	for _, lag := range []int{1, 2, 4} {
		for _, yaw := range []float32{-90, -60, -120} {
			for _, sprint := range []bool{false, true} {
				for _, bare := range []bool{false, true} {
					worst, sent := flyAlong(t, blocks, lag, yaw, sprint, bare)
					t.Logf("lag %d yaw %v sprint %v bare %v: %.3f blocks off, %d teleports", lag, yaw, sprint, bare, worst, sent)
					if worst > 0.05 || sent > 5 {
						t.Errorf("lag %d yaw %v sprint %v bare %v: %.3f blocks off, %d teleports", lag, yaw, sprint, bare, worst, sent)
					}
				}
			}
		}
	}
}

// bare: the input after the answer to a teleport comes without the client's step of that tick.
func flyAlong(t *testing.T, blocks map[[3]int]string, lag int, yaw float32, sprint, bare bool) (worst float64, sent int) {
	p, take := blockPlayer(t, blocks)
	p.self.mode, p.self.flying, p.self.mayFly, p.self.flySpeed = GameCreative, true, true, 0.05
	p.mv.sprinting, p.mv.tpLag = sprint, float64(lag)
	type tp struct {
		at       int
		id       int32
		pos, vel mgl64.Vec3
	}
	var way []tp
	pos, vel := mgl64.Vec3{2.5, 66.7, 8.5}, mgl64.Vec3{}
	p.mv.reset(pos, yaw, 0)
	p.mv.tpLag = float64(lag)
	srvPos, srv := pos, flightState{known: true}
	take()
	p.java.out = nil
	for i := 0; i < 40; i++ {
		answered := false
		for len(way) > 0 && way[0].at <= i {
			w := way[0]
			way = way[1:]
			answered = true
			pos, vel = pos.Add(w.pos), vel.Add(w.vel)
			javaIn(t, p, latest.ServerboundPlayAcceptTeleportation, func(o *wire.Writer) { o.VarInt(w.id) })
			javaIn(t, p, latest.ServerboundPlayMovePlayerPosRot, func(o *wire.Writer) { movePacket(o, pos, yaw, 0) })
		}
		p.mv.keys, p.mv.sprinting = keyForward, sprint
		in := p.flightInput()
		vel = vel.Add(p.flightAccel(in))
		p.boxesNear(pos, vel)
		order := [3]int{1, 0, 2}
		if math.Abs(vel[2]) > math.Abs(vel[0]) {
			order = [3]int{1, 2, 0}
		}
		got := sweep(p.mv.col.near[1], pos, vel, order)
		left, side, _ := stopped(got, vel)
		var flags byte
		if side {
			flags = 2
		}
		pos, vel = pos.Add(got), mul(left, mgl64.Vec3{airDrag, flyDrag, airDrag})
		javaIn(t, p, latest.ServerboundPlayPlayerInput, func(o *wire.Writer) { o.Byte(keyForward) })
		if !bare || !answered {
			javaIn(t, p, latest.ServerboundPlayMovePlayerPosRot, func(o *wire.Writer) { movePacket(o, pos, yaw, flags) })
		}
		javaIn(t, p, latest.ServerboundPlayClientTickEnd, nil)
		if pos[0] > 14 || pos[2] < 1 || pos[2] > 15 {
			break // the end of the chunk
		}
		srvPos, _, _ = p.stepFlight(srvPos, &srv, in)
		for _, in := range take() {
			d := reported(in).Sub(srvPos)
			worst = max(worst, d.Len())
			if v := srv.vel; math.Abs(v[1]) < flyEps { // BDS takes on the height it hears
				srv.vel[1], srvPos[1] = d[1], srvPos[1]+d[1]
			}
		}
		for _, o := range p.java.out {
			if o.id != latest.ClientboundPlayPlayerPosition {
				continue
			}
			sent++
			r := wire.NewReader(o.w.B)
			w := tp{at: i + lag, id: r.VarInt()}
			if i%3 == 2 && lag > 1 {
				w.at++ // later than usual
			}
			if n := len(way); n > 0 {
				w.at = max(w.at, way[n-1].at)
			}
			w.pos = mgl64.Vec3{r.Float64(), r.Float64(), r.Float64()}
			w.vel = mgl64.Vec3{r.Float64(), r.Float64(), r.Float64()}
			way = append(way, w)
		}
		p.java.out = nil
	}
	return worst, sent
}

func movePacket(o *wire.Writer, pos mgl64.Vec3, yaw float32, flags byte) {
	o.Float64(pos[0])
	o.Float64(pos[1])
	o.Float64(pos[2])
	o.Float32(yaw)
	o.Float32(0)
	o.Byte(flags)
}

// A teleport for a small difference right before a block whose boxes are not known: the reckoning ends
// there for both players. With only BDS's stopped, the client was put back by its own steps.
func TestFlightTeleportBeforeUnknownBlock(t *testing.T) {
	blocks := map[[3]int]string{}
	for z := 0; z < 16; z++ {
		for y := 66; y < 70; y++ {
			blocks[[3]int{8, y, z}] = "moving_block"
		}
	}
	for _, lag := range []int{1, 2, 3, 5, 8} {
		p, take := blockPlayer(t, blocks)
		p.self.mode, p.self.flying, p.self.mayFly, p.self.flySpeed = GameCreative, true, true, 0.05
		pos := mgl64.Vec3{4.0, 66.7, 8.5}
		p.mv.reset(pos, -90, 0)
		p.mv.tpLag, p.mv.sprinting, p.mv.keys = float64(lag), true, keyForward
		tick := func() {
			pos[0] += 0.8
			javaIn(t, p, latest.ServerboundPlayMovePlayerPosRot, func(o *wire.Writer) { movePacket(o, pos, -90, 0) })
			javaIn(t, p, latest.ServerboundPlayClientTickEnd, nil)
		}
		tick()
		tick()
		take()
		p.java.out = nil
		const off = -0.05
		p.mv.flight.hold, p.mv.flight.off = true, mgl64.Vec3{off}
		p.mv.lastPos[0] += off
		tick()
		sent := 0
		for _, o := range p.java.out {
			if o.id == latest.ClientboundPlayPlayerPosition {
				sent++
				r := wire.NewReader(o.w.B)
				r.VarInt()
				if given := r.Float64(); math.Abs(given-off) > 0.05 {
					t.Errorf("lag %d: given %.3f, the players are %.3f apart", lag, given, off)
				}
			}
		}
		if sent != 1 {
			t.Errorf("lag %d: %d teleports", lag, sent)
		}
	}
}

// The ping is the guess for the first teleport after a join; one that was timed counts from then on.
func TestFirstTeleportLag(t *testing.T) {
	p, _ := movePlayer(t)
	m := &p.mv
	m.guessLag(2 * time.Second) // still loading
	if m.lagTicks() != 0 {
		t.Errorf("a client that is loading: %d ticks", m.lagTicks())
	}
	m.guessLag(100 * time.Millisecond)
	m.reset(m.pos, 0, 0)
	if m.lagTicks() != 2 {
		t.Errorf("100 ms: %d more inputs before the client has it, want 2", m.lagTicks())
	}
	m.tpTimed = true
	m.guessLag(300 * time.Millisecond)
	if m.lagTicks() != 2 {
		t.Errorf("a timed lag was replaced: %d", m.lagTicks())
	}
}
