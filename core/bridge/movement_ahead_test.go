package bridge

import (
	"math"
	"testing"

	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// TestCorrectionWhileInAir: BDS jumped, the standing client did not. The inputs follow the server's jump,
// the client is put on it, and when it jumps again from there (it still thinks it stands) it is put back
// on it, with no sum of the two jumps.
func TestCorrectionWhileInAir(t *testing.T) {
	p, take := movePlayer(t)
	stoneFloor(t, p)
	at := mgl64.Vec3{8.5, 64, 8.5}
	p.mv.reset(at, 0, 0)
	for i := 0; i < 5; i++ {
		tick(t, p, 0, at, 0, 0, true)
	}
	take()

	// The server's jump: 0.42 up in the last input, 0.3332 to go.
	y, vy := at[1]+0.42, 0.3332
	p.dispatchBedrock(&packet.CorrectPlayerMovePrediction{
		Position: mgl32.Vec3{8.5, float32(y + eyeHeight), 8.5}, Delta: mgl32.Vec3{0, float32(vy), 0}, Tick: p.mv.tick})
	if !p.mv.air.on || len(p.mv.pending) != 1 {
		t.Fatalf("not on the server's arc: %+v, %d teleports", p.mv.air, len(p.mv.pending))
	}
	cy, cvy, ground := at[1], -0.0784, true
	accept := func() {
		id := p.mv.air.id
		cy, cvy = y, vy
		javaIn(t, p, latest.ServerboundPlayAcceptTeleportation, func(w *wire.Writer) { w.VarInt(id) })
		// The client answers with where it is now, before its tick.
		javaIn(t, p, latest.ServerboundPlayMovePlayerPosRot, func(w *wire.Writer) {
			w.Float64(8.5)
			w.Float64(cy)
			w.Float64(8.5)
			w.Float32(0)
			w.Float32(0)
			w.Byte(0)
		})
	}
	tries := 0
	for i := 0; i < 20 && y > at[1]; i++ {
		if p.mv.air.on && !p.mv.air.there {
			accept()
			tries++
			if ground { // the client jumps from where it was put
				cvy = 0.42
			}
			ground = false
		}
		cy += cvy
		cvy = (cvy - 0.08) * 0.98
		y += vy
		vy = (vy - 0.08) * 0.98
		if y <= at[1] {
			break
		}
		tick(t, p, keyJump, mgl64.Vec3{8.5, cy, 8.5}, 0, 0, false)
		for _, in := range take() {
			if d := float64(in.Position[1]) - eyeHeight - y; math.Abs(d) > 0.06 {
				t.Fatalf("input %d: told %.3f, the server is at %.3f", i, float64(in.Position[1])-eyeHeight, y)
			}
			if in.InputData.Load(packet.InputFlagStartJumping) {
				t.Fatalf("input %d: a jump in the air was told (tries %d, air %+v)", i, tries, p.mv.air)
			}
		}
	}
	if tries != 2 || p.mv.air.on {
		t.Fatalf("%d teleports (want 2), still following %v", tries, p.mv.air.on)
	}
}

// stoneFloor gives the player a floor at y 64 in chunk 0 0.
func stoneFloor(t *testing.T, p *Player) {
	t.Helper()
	stone := p.rem.pal.ServerToIndex(uint32(rid(t, p, "minecraft:stone")))
	c := chunk.New(p.world.reg, p.world.r)
	for x := uint8(0); x < 16; x++ {
		for z := uint8(0); z < 16; z++ {
			c.SetBlock(x, 63, z, 0, stone)
		}
	}
	p.world.cols[ChunkPos{0, 0}] = &column{c: c}
}

// TestTeleportWhileRunning: BDS drops the input after its teleport and runs the later ones that were
// under way from a standstill.
func TestTeleportWhileRunning(t *testing.T) {
	p, _ := movePlayer(t)
	stoneFloor(t, p)
	p.self.speed = 0.1
	p.mv.reset(mgl64.Vec3{8.5, 64, 2}, 0, 0)
	for i := 0; i < 8; i++ {
		tick(t, p, keyForward, mgl64.Vec3{8.5, 64, 2 + 0.2*float64(i)}, 0, 0, true)
	}
	to := mgl64.Vec3{8.5, 64, 9}
	if a := p.runOn(to, p.mv.tick-1); a.pos != to || a.vel[1] != -0.08*0.98 {
		t.Errorf("one input under way: %v speed %v, want at rest at the target", a.pos, a.vel)
	}
	// The first step from a standstill, walking: 0.98 of the ground speed 0.1.
	if a := p.runOn(to, p.mv.tick-2); math.Abs(a.pos[2]-9.098) > 1e-3 {
		t.Errorf("two inputs under way: z %.4f, want 9.098", a.pos[2])
	}
	if a := p.runOn(to, 0); a.pos != to {
		t.Errorf("no tick named: %v", a.pos)
	}
}

// TestTeleportOntoSlab: the floor is where the block ends, not at the next whole height.
func TestTeleportOntoSlab(t *testing.T) {
	p, take := movePlayer(t)
	stoneFloor(t, p)
	slab := p.rem.pal.ServerToIndex(uint32(rid(t, p, "minecraft:smooth_stone_slab")))
	for x := uint8(0); x < 16; x++ {
		for z := uint8(0); z < 16; z++ {
			p.world.cols[ChunkPos{0, 0}].c.SetBlock(x, 64, z, 0, slab)
		}
	}
	p.self.speed = 0.1
	to := mgl64.Vec3{8.5, 64.5, 2}
	if !p.standsAt(to) || p.standsAt(to.Add(mgl64.Vec3{0, 0.5, 0})) {
		t.Fatal("floor of the slab")
	}
	p.mv.reset(to, 0, 0)
	p.mv.ahead = ahead{on: true, pos: to, vel: mgl64.Vec3{0, -0.0784, 0}, ground: true}
	in := moveInput{move: [2]float64{0, 1}}
	for i := 0; i < 10; i++ {
		p.stepAhead(&p.mv.ahead, in)
	}
	if a := p.mv.ahead; math.Abs(a.pos[1]-64.5) > 1e-6 || !a.ground || a.pos[2] < 3 {
		t.Fatalf("walked ten ticks on slabs to %v, on the ground %v", a.pos, a.ground)
	}
	take()
}

// TestTeleportOntoScaffolding: its top is a floor, but not for a player that sneaks or is inside of it.
func TestTeleportOntoScaffolding(t *testing.T) {
	for _, c := range []struct {
		y      float64
		keys   byte
		stands bool
	}{{65, 0, true}, {65, keyShift, false}, {64.5, 0, false}} {
		p, take := movePlayer(t)
		stoneFloor(t, p)
		id := p.rem.pal.ServerToIndex(uint32(rid(t, p, "minecraft:scaffolding")))
		for x := uint8(0); x < 16; x++ {
			for z := uint8(0); z < 16; z++ {
				p.world.cols[ChunkPos{0, 0}].c.SetBlock(x, 64, z, 0, id)
			}
		}
		p.self.speed = 0.1
		to := mgl64.Vec3{8.5, c.y, 2}
		p.mv.reset(to, 0, 0)
		p.mv.keys = c.keys
		if got := p.standsAt(to); got != c.stands {
			t.Errorf("y %v, keys %d: stands %v", c.y, c.keys, got)
		}
		a := ahead{pos: to, vel: mgl64.Vec3{0, -0.0784, 0}, ground: c.stands}
		for i := 0; i < 10; i++ {
			p.stepAhead(&a, moveInput{move: [2]float64{0, 1}, sneak: c.keys&keyShift != 0})
		}
		if up := a.pos[1] == c.y && a.ground; up != c.stands || a.pos[2] < 2.3 {
			t.Errorf("y %v, keys %d: ten ticks later at %v, on the ground %v", c.y, c.keys, a.pos, a.ground)
		}
		take()
	}
}

// TestTeleportFromAirAndGround: a player who was in the air starts with no speed down, one on the
// ground keeps its resting speed; the input BDS drops moves nobody.
func TestTeleportFromAirAndGround(t *testing.T) {
	p, _ := movePlayer(t)
	stoneFloor(t, p)
	p.self.speed = 0.1
	p.mv.reset(mgl64.Vec3{8.5, 64, 2}, 0, 0)
	for i := 0; i < 4; i++ {
		tick(t, p, keyForward, mgl64.Vec3{8.5, 64, 2 + 0.2*float64(i)}, 0, 0, true)
	}
	m := &p.mv
	to := mgl64.Vec3{8.5, 64, 9}
	e := &m.history[m.tick%historyLen]
	for _, ground := range []bool{true, false} {
		e.ground = ground
		a := p.runOn(to, m.tick)
		if a.ground != ground || (a.vel[1] == 0) == ground || a.skip != m.tick+1 {
			t.Errorf("on the ground before %v: %+v", ground, a)
		}
	}
	in := moveInput{move: [2]float64{0, 1}}
	m.ahead = ahead{on: true, pos: to, ground: true, since: m.tick}
	if said := p.runAhead(to, mgl64.Vec3{}, in); said[2] < 9.09 {
		t.Errorf("an input that is not dropped moved to %v", said)
	}
	m.ahead = ahead{on: true, pos: to, ground: true, since: m.tick, skip: m.tick}
	if said := p.runAhead(to, mgl64.Vec3{}, in); said != to {
		t.Errorf("the dropped input moved to %v", said)
	}
}

// TestAirWaitsForTheClientsTick: the client's answer to a teleport is no tick of it: compared then, it
// looks one tick behind.
func TestAirWaitsForTheClientsTick(t *testing.T) {
	p, take := movePlayer(t)
	stoneFloor(t, p)
	m := &p.mv
	m.reset(mgl64.Vec3{8.5, 70, 8.5}, 0, 0)
	m.tick = 5
	m.air = airState{on: true, there: true, tries: 1, srv: ahead{pos: m.pos, vel: mgl64.Vec3{0.2, -0.1, 0}}}
	m.fresh = true
	p.runAir(m.pos, mgl64.Vec3{}, moveInput{})
	if len(m.pending) != 0 || !m.air.on {
		t.Errorf("judged at once: %+v", m.pending)
	}
	m.fresh = false
	p.runAir(m.pos, mgl64.Vec3{}, moveInput{})
	if len(m.pending) != 1 {
		t.Errorf("not judged after a tick")
	}
	take()
}

// TestSmallStepDownWhileLanding: a client that lands before it gets a step down is not put into the floor.
func TestSmallStepDownWhileLanding(t *testing.T) {
	p, _ := movePlayer(t)
	stoneFloor(t, p)
	m := &p.mv
	fall := func(y, vy float64, lag int) float64 {
		m.reset(mgl64.Vec3{8.5, y, 8.5}, 0, 0)
		m.tick, m.onGround, m.tpLag, m.pending = 5, false, float64(lag), nil
		m.history[5] = sentTick{tick: 5, pos: m.pos, vel: mgl64.Vec3{0, vy, 0}}
		p.pushClient(mgl64.Vec3{0.01, -0.002, 0}, mgl64.Vec3{}, mgl64.Vec3{})
		return m.pending[0].given[1]
	}
	if d := fall(64.6, -0.3, 3); d != 0 {
		t.Errorf("about to land: given %v", d)
	}
	if d := fall(64.25, 0, 3); d != 0 { // slow at first
		t.Errorf("at the top of a jump: given %v", d)
	}
	if d := fall(80, -0.3, 3); d != -0.002 {
		t.Errorf("high up: given %v", d)
	}
	if off := m.pending[0].offset; off[1] != -0.002 {
		t.Errorf("BDS is told %v", off)
	}
	// Beside a wall at x 10, walking into it: 0.05 away now, there when the step comes.
	stone := p.rem.pal.ServerToIndex(uint32(rid(t, p, "minecraft:stone")))
	for z := uint8(0); z < 16; z++ {
		p.world.cols[ChunkPos{0, 0}].c.SetBlock(10, 64, z, 0, stone)
		p.world.cols[ChunkPos{0, 0}].c.SetBlock(10, 65, z, 0, stone)
	}
	m.reset(mgl64.Vec3{9.65, 64, 8.5}, 0, 0)
	m.tick, m.onGround, m.tpLag, m.pending = 5, true, 3, nil
	m.history[5] = sentTick{tick: 5, pos: m.pos, vel: mgl64.Vec3{0.1, -0.0784, 0}, ground: true}
	p.pushClient(mgl64.Vec3{0.003, 0, 0.004}, mgl64.Vec3{}, mgl64.Vec3{})
	if d := m.pending[0].given; d[0] != 0 || d[2] != 0.004 {
		t.Errorf("at the wall: given %v", d)
	}
}

// TestStepOut: only the end of a step counts.
func TestStepOut(t *testing.T) {
	pillar := []aabb{{mgl64.Vec3{9, 64, 14}, mgl64.Vec3{10, 66, 15}}}
	floor := []aabb{{mgl64.Vec3{0, 63, 0}, mgl64.Vec3{16, 64, 16}}}
	for _, c := range []struct {
		name         string
		boxes        []aabb
		pos, d, want mgl64.Vec3
	}{
		{"past a corner", pillar, mgl64.Vec3{8.7, 64, 14.2}, mgl64.Vec3{0.88, 0, -0.51}, mgl64.Vec3{0.88, 0, -0.51}},
		{"a hair into the wall", pillar, mgl64.Vec3{8.7, 64, 14.2}, mgl64.Vec3{0.01, 0, 0.02}, mgl64.Vec3{0, 0, 0.02}},
		{"deep in the pillar", pillar, mgl64.Vec3{8.7, 64, 14.2}, mgl64.Vec3{0.5, 0, 0}, mgl64.Vec3{0.5, 0, 0}},
		{"into the floor", floor, mgl64.Vec3{8, 64, 8}, mgl64.Vec3{0.1, -0.3, 0}, mgl64.Vec3{0.1, 0, 0}},
		{"near the floor", floor, mgl64.Vec3{8, 64.1, 8}, mgl64.Vec3{0, -0.3, 0}, mgl64.Vec3{0, -0.1, 0}},
		{"free", floor, mgl64.Vec3{8, 65, 8}, mgl64.Vec3{0.1, -0.3, 0}, mgl64.Vec3{0.1, -0.3, 0}},
	} {
		if got := stepOut(c.boxes, c.pos, c.d); got.Sub(c.want).Len() > 1e-6 {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestDroppedLiftIsNoMotion: what the client has no room for is dropped, and that is no speed of it.
func TestDroppedLiftIsNoMotion(t *testing.T) {
	p, _ := movePlayer(t)
	stoneFloor(t, p)
	stone := p.rem.pal.ServerToIndex(uint32(rid(t, p, "minecraft:stone")))
	for y := int16(64); y < 66; y++ {
		p.world.cols[ChunkPos{0, 0}].c.SetBlock(9, y, 8, 0, stone)
	}
	m := &p.mv
	m.reset(mgl64.Vec3{8.7, 64, 8.5}, 0, 0)
	m.lift = mgl64.Vec3{0.6, 0, 0}
	m.lastPos = m.at()
	p.settleLift()
	if d := m.at().Sub(m.lastPos); m.lift[0] != 0 || d.Len() > 1e-6 {
		t.Errorf("lift %v, motion %v", m.lift, d)
	}
}

// TestCorrectionInPowderSnow: the client stopped for a tick on top of powder snow, the server's player fell
// into it. Both sink at the same steady speed from there, so the inputs must not fall ahead.
func TestCorrectionInPowderSnow(t *testing.T) {
	p, take := movePlayer(t)
	stoneFloor(t, p)
	snow := p.rem.pal.ServerToIndex(uint32(rid(t, p, "minecraft:powder_snow")))
	for x := uint8(0); x < 16; x++ {
		for z := uint8(0); z < 16; z++ {
			for y := int16(64); y < 68; y++ {
				p.world.cols[ChunkPos{0, 0}].c.SetBlock(x, y, z, 0, snow)
			}
		}
	}
	p.mv.reset(mgl64.Vec3{8.5, 69, 8.5}, 0, 0)
	p.mv.tpLag = 5
	for _, y := range []float64{68.5026, 67.9376, 67.9} {
		tick(t, p, 0, mgl64.Vec3{8.5, y, 8.5}, 0, 0, y == 67.9)
	}
	at := p.mv.tick
	y, srv := 67.9-0.1176, 66.9934-0.1176
	tick(t, p, 0, mgl64.Vec3{8.5, y, 8.5}, 0, 0, false)
	take()
	p.dispatchBedrock(&packet.CorrectPlayerMovePrediction{
		Position: mgl32.Vec3{8.5, float32(66.9934 + eyeHeight), 8.5}, Delta: mgl32.Vec3{0, -0.0784, 0}, Tick: at})
	for i := 0; i < 5; i++ {
		y, srv = y-0.1176, srv-0.1176
		tick(t, p, 0, mgl64.Vec3{8.5, y, 8.5}, 0, 0, false)
		for _, in := range take() {
			if got := float64(in.Position[1]) - eyeHeight; math.Abs(got-srv) > 0.1 {
				t.Fatalf("input %d: told %.3f, the server is at %.3f", i, got, srv)
			}
		}
	}
}

// TestCorrectionBackIntoWater: the client is on the edge of a pool, BDS's player fell back in. The client
// is put there, and the inputs until then do not run ahead of it with the speed.
func TestCorrectionBackIntoWater(t *testing.T) {
	p, take := movePlayer(t)
	stoneFloor(t, p)
	water := p.rem.pal.ServerToIndex(uint32(rid(t, p, "minecraft:water")))
	for x := uint8(0); x < 16; x++ {
		for z := uint8(0); z < 8; z++ {
			for y := int16(60); y < 64; y++ {
				p.world.cols[ChunkPos{0, 0}].c.SetBlock(x, y, z, 0, water)
			}
		}
	}
	at := mgl64.Vec3{8.5, 64, 7.76}
	p.mv.reset(at, 0, 0)
	for i := 0; i < 5; i++ {
		tick(t, p, 0, at, 0, 0, true)
	}
	take()
	p.dispatchBedrock(&packet.CorrectPlayerMovePrediction{
		Position: mgl32.Vec3{8.5, float32(63.17 + eyeHeight), 7.7}, Delta: mgl32.Vec3{0, -0.2835, 0}, Tick: p.mv.tick})
	if len(p.mv.pending) != 1 || p.mv.pending[0].drift != (mgl64.Vec3{}) {
		t.Fatalf("teleports under way: %+v", p.mv.pending)
	}
	if d := p.mv.pos.Sub(mgl64.Vec3{8.5, 63.17, 7.7}).Len(); d > 1e-3 || p.mv.air.on {
		t.Fatalf("client taken to be at %v, on an arc %v", p.mv.pos, p.mv.air.on)
	}
}

// TestCorrectionAtWeb: the server's player hangs at the edge of a web, soon after a teleport, while the
// client fell past it. The inputs stay with the server's player, which hardly sinks.
func TestCorrectionAtWeb(t *testing.T) {
	p, take := movePlayer(t)
	stoneFloor(t, p)
	web := p.rem.pal.ServerToIndex(uint32(rid(t, p, "minecraft:web")))
	for x := uint8(0); x < 16; x++ {
		for z := uint8(10); z < 14; z++ {
			p.world.cols[ChunkPos{0, 0}].c.SetBlock(x, 64, z, 0, web)
			p.world.cols[ChunkPos{0, 0}].c.SetBlock(x, 65, z, 0, web)
		}
	}
	p.mv.reset(mgl64.Vec3{8.5, 65, 9.7}, 0, 0)
	tick(t, p, 0, mgl64.Vec3{8.5, 64.4, 9.8}, 0, 0, false)
	p.mv.ahead = ahead{on: true, gone: true, pos: mgl64.Vec3{8.5, 64.4, 9.8}, since: p.mv.tick}
	take()
	p.dispatchBedrock(&packet.CorrectPlayerMovePrediction{
		Position: mgl32.Vec3{8.5, float32(64.78 + eyeHeight), 9.85}, Delta: mgl32.Vec3{0, -0.0784, 0}, Tick: p.mv.tick})
	for i := 0; i < 4; i++ {
		tick(t, p, 0, mgl64.Vec3{8.5, 64.4 - 0.0039*float64(i+1), 9.8}, 0, 0, false)
		for _, in := range take() {
			if got := float64(in.Position[1]) - eyeHeight; math.Abs(got-64.78) > 0.05 {
				t.Fatalf("input %d: told %.3f, the server is at 64.78", i, got)
			}
		}
	}
}

// TestAheadEndsInWeb: the server's player, followed after a teleport, walks into a web. From there on its
// way is not reckoned any more.
func TestAheadEndsInWeb(t *testing.T) {
	p, _ := movePlayer(t)
	stoneFloor(t, p)
	web := p.rem.pal.ServerToIndex(uint32(rid(t, p, "minecraft:web")))
	for x := uint8(0); x < 16; x++ {
		p.world.cols[ChunkPos{0, 0}].c.SetBlock(x, 64, 10, 0, web)
	}
	at := mgl64.Vec3{8.5, 64, 8.5}
	for _, air := range []bool{false, true} {
		p.mv.reset(at, 0, 0)
		tick(t, p, 0, at, 0, 0, true)
		srv := ahead{on: true, gone: true, judged: true, pos: mgl64.Vec3{8.5, 64, 9.8}, vel: mgl64.Vec3{0, 0, 0.2}, ground: true, since: p.mv.tick}
		if air {
			p.mv.air = airState{on: true, srv: srv}
		} else {
			p.mv.ahead = srv
		}
		tick(t, p, 0, at, 0, 0, true)
		if p.mv.ahead.on || p.mv.air.on {
			t.Fatalf("air %v: still followed into the web", air)
		}
	}
}
