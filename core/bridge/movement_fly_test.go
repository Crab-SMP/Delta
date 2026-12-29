package bridge

import (
	"math"
	"testing"

	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"

	"delta/core/internal/blocks"
)

func TestSweep(t *testing.T) {
	at := playerBox(mgl64.Vec3{0.5, 100.2, 0.5})
	slab := blocks.Box{0, 100, 1, 1, 100.5, 2}
	got := sweep(at, mgl64.Vec3{0, 0, 0.5}, []blocks.Box{slab}, 1, 0, 2)
	if math.Abs(got[2]-0.2) > 1e-9 {
		t.Fatalf("stopped after %v, want 0.2", got[2])
	}
	if got = sweep(at, mgl64.Vec3{0, bdsStep, 0.5}, []blocks.Box{slab}, 1, 0, 2); got[2] != 0.5 || got[1] != bdsStep {
		t.Fatalf("over the slab: %v", got)
	}
	if got = sweep(moved(at, got), mgl64.Vec3{0, -bdsStep, 0}, []blocks.Box{slab}, 1); math.Abs(got[1]-(100.5-100.2-bdsStep)) > 1e-9 {
		t.Fatalf("down onto the slab: %v", got)
	}
	if !overlaps(at, []blocks.Box{{0, 100, 0, 1, 101, 1}}) || overlaps(at, []blocks.Box{slab}) {
		t.Fatal("overlaps")
	}
}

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
	accel := mgl64.Vec3{2 * 0.05 * flyAccel}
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
			to, _, ok := p.stepFlight(pos, &f, accel)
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
	for _, lag := range []int{1, 2, 4} {
		for _, yaw := range []float32{-90, -60, -120} {
			for _, sprint := range []bool{false, true} {
				worst, sent := flyAlong(t, blocks, lag, yaw, sprint)
				t.Logf("lag %d yaw %v sprint %v: %.3f blocks off, %d teleports", lag, yaw, sprint, worst, sent)
				if worst > 0.05 || sent > 25 {
					t.Errorf("lag %d yaw %v sprint %v: %.3f blocks off, %d teleports", lag, yaw, sprint, worst, sent)
				}
			}
		}
	}
}

func flyAlong(t *testing.T, blocks map[[3]int]string, lag int, yaw float32, sprint bool) (worst float64, sent int) {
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
		for len(way) > 0 && way[0].at <= i {
			w := way[0]
			way = way[1:]
			pos, vel = pos.Add(w.pos), vel.Add(w.vel)
			javaIn(t, p, latest.ServerboundPlayAcceptTeleportation, func(o *wire.Writer) { o.VarInt(w.id) })
			javaIn(t, p, latest.ServerboundPlayMovePlayerPosRot, func(o *wire.Writer) { movePacket(o, pos, yaw, 0) })
		}
		p.mv.keys, p.mv.sprinting = keyForward, sprint
		accel := p.flightAccel()
		vel = vel.Add(accel)
		_, boxes, _ := p.boxesNear(pos, vel)
		axes := []int{1, 0, 2}
		if math.Abs(vel[2]) > math.Abs(vel[0]) {
			axes = []int{1, 2, 0}
		}
		got := sweep(playerBox(pos), vel, boxes, axes...)
		var flags byte
		for _, k := range []int{0, 2} {
			if got[k] != vel[k] {
				vel[k], flags = 0, 2
			}
		}
		pos, vel = pos.Add(got), mul(vel, mgl64.Vec3{airDrag, flyDrag, airDrag})
		javaIn(t, p, latest.ServerboundPlayPlayerInput, func(o *wire.Writer) { o.Byte(keyForward) })
		javaIn(t, p, latest.ServerboundPlayMovePlayerPosRot, func(o *wire.Writer) { movePacket(o, pos, yaw, flags) })
		javaIn(t, p, latest.ServerboundPlayClientTickEnd, nil)
		if pos[0] > 14 || pos[2] < 1 || pos[2] > 15 {
			break // the end of the chunk
		}
		srvPos, _, _ = p.stepFlight(srvPos, &srv, accel)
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
