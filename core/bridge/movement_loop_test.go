package bridge

import (
	"fmt"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"delta/core/internal/bdsphys"
	"delta/core/internal/javaphys"
)

// A whole round without a game: a Java client (javaphys) that has every packet some ticks late, the bridge,
// and a server (bdsphys) that takes the inputs, some ticks late too, and corrects as BDS does. Both sides move
// by the packages the bridge itself uses, so this tests what the bridge makes of them, not whether the
// packages are right: that is what the recordings are for.
type loop struct {
	rocket      uint64 // the input a rocket was used after, and how long that pushes
	rocketTicks int
	// A rocket the bridge gave the client, and whether it was there at the end of the client's last tick: it
	// moves the player from the tick after that one.
	rocketOn, rocketSeen bool
	boosted, pushed      []uint64 // the inputs the client and the server were pushed in
	rockets              []uint64 // further inputs a rocket was used after

	t    *testing.T
	p    *Player
	take func() []*packet.PlayerAuthInput

	up, down int // ticks from the bridge to the server and back, and from the bridge to the client and back
	jitter   int // the client's way takes up to this many ticks longer
	n        int

	cli   javaphys.State
	keys  byte
	yaw   float32
	pitch float32
	said  mgl64.Vec3
	still int
	toCli []lateJava

	srv   bdsphys.State
	toSrv []*packet.PlayerAuthInput
	toUs  []lateBedrock
	last  uint64 // the last input taken
	drops bool   // the next input is dropped: a teleport
	push  *bdsphys.Vec3
	using bool           // the client uses an item
	uses  map[uint64]int // by the input before it: 1 a use, 0 its end, more a trident's launch by level-1
	slow  float32
	flown uint8
	off   int // inputs in a row with a difference
	quiet int // ticks without a correction after the last one
	since int // inputs since a push or a teleport

	all *moveWorld // the server's blocks, when the bridge does not have all of them

	corrections, teleports int
	worst, worstMove       float64 // told against the server; the client's largest step by a teleport
	tail                   float64 // the client from the server's player at the end
}

type lateJava struct {
	at       int
	id       int32
	pos, vel mgl64.Vec3
	flags    int32
	ping     bool
	rocket   int // 1 the client gets its rocket, -1 it goes
}

type lateBedrock struct {
	at int
	pk packet.Packet
}

func newLoop(t *testing.T, blocks map[[3]int]string, pos mgl64.Vec3, up, down int) *loop {
	t.Helper()
	p, take := blockPlayer(t, blocks)
	for x := int32(-1); x <= 3; x++ {
		for z := int32(-1); z <= 3; z++ {
			if c := (ChunkPos{x, z}); p.world.cols[c] == nil {
				p.world.cols[c] = &column{c: chunk.New(p.world.reg, p.world.r)}
			}
		}
	}
	for _, c := range p.world.cols {
		c.sent = true
	}
	l := &loop{t: t, p: p, take: take, up: up, down: down, said: pos, still: 20, since: 100}
	l.cli = javaphys.State{Pos: javaphys.Vec3(pos), Vel: javaphys.Vec3{0, restFall, 0}, OnGround: true}
	l.srv = bdsphys.State{Pos: vec3f(pos), Vel: bdsphys.Vec3{0, restFall, 0}, OnGround: true, Width: 0.6, Height: 1.8, Credit: 0.5}
	p.self.speed = 0.1
	p.mv.reset(pos, 0, 0)
	p.mv.tpLag, p.mv.tpTimed = float64(down+1), true
	p.mv.tick = 100
	take()
	p.java.out = nil
	return l
}

func (l *loop) blocks() *moveWorld {
	p := l.p
	w := *p.moves()
	return &w
}

func (l *loop) step(sprint bool) {
	p, t := l.p, l.t
	l.n++
	// What the server sent.
	for len(l.toUs) > 0 && l.toUs[0].at <= l.n {
		p.dispatchBedrock(l.toUs[0].pk)
		l.toUs = l.toUs[1:]
	}
	l.java()
	// What the bridge sent.
	for len(l.toCli) > 0 && l.toCli[0].at <= l.n {
		o := l.toCli[0]
		l.toCli = l.toCli[1:]
		if o.rocket != 0 {
			l.rocketOn = o.rocket > 0
			continue
		}
		if o.ping {
			javaIn(t, p, latest.ServerboundPlayPong, func(w *wire.Writer) { w.Int32(o.id) })
			continue
		}
		for i := range 3 {
			if o.flags&(relX<<i) != 0 {
				l.cli.Pos[i] += o.pos[i]
			} else {
				l.cli.Pos[i] = o.pos[i]
			}
			if o.flags&(relDX<<i) != 0 {
				l.cli.Vel[i] += o.vel[i]
			} else {
				l.cli.Vel[i] = o.vel[i]
			}
		}
		if o.flags&relX != 0 {
			l.worstMove = max(l.worstMove, o.pos.Len())
		}
		l.teleports++
		javaIn(t, p, latest.ServerboundPlayAcceptTeleportation, func(w *wire.Writer) { w.VarInt(o.id) })
		at := mgl64.Vec3(l.cli.Pos)
		javaIn(t, p, latest.ServerboundPlayMovePlayerPosRot, func(w *wire.Writer) { movePacket(w, at, l.yaw, 0) })
	}
	// The client's tick.
	javaIn(t, p, latest.ServerboundPlayPlayerInput, func(w *wire.Writer) { w.Byte(l.keys) })
	p.mv.sprinting = sprint
	l.cli.Flying = p.self.flying
	was := l.cli.OnGround
	in := javaphys.Input{Yaw: l.yaw, Pitch: l.pitch, Jump: l.keys&keyJump != 0, Shift: l.keys&keyShift != 0, Sprint: sprint, Using: l.using,
		UseSpeed: p.mv.use.java} // as the stack of the item says
	for i, k := range [2][2]byte{{keyLeft, keyRight}, {keyForward, keyBackward}} {
		if l.keys&k[0] != 0 {
			in.Move[i]++
		}
		if l.keys&k[1] != 0 {
			in.Move[i]--
		}
	}
	at := p.javaAttributes()
	if l.rocketSeen {
		l.cli.BoostTicks = 1
		l.boosted = append(l.boosted, p.mv.tick+1)
	}
	l.rocketSeen = l.rocketOn
	l.cli = javaphys.Step(l.cli, &in, &at, l.blocks())
	var flags byte
	if l.cli.OnGround {
		flags |= 1
	}
	if l.cli.HorizontalHit {
		flags |= 2
	}
	pos := mgl64.Vec3(l.cli.Pos)
	l.still++
	if pos.Sub(l.said).Len() > 2e-4 || l.still >= 20 {
		l.said, l.still = pos, 0
		javaIn(t, p, latest.ServerboundPlayMovePlayerPosRot, func(w *wire.Writer) {
			movePacket(w, pos, l.yaw, l.pitch)
			w.B[len(w.B)-1] = flags
		})
	} else if was != l.cli.OnGround {
		javaIn(t, p, latest.ServerboundPlayMovePlayerStatusOnly, func(w *wire.Writer) { w.Byte(flags) })
	}
	javaIn(t, p, latest.ServerboundPlayClientTickEnd, nil)
	l.java()
	l.toSrv = append(l.toSrv, l.take()...)
	for len(l.toSrv) > l.up {
		l.serve(l.toSrv[0])
		l.toSrv = l.toSrv[1:]
	}
}

func (l *loop) java() {
	for _, o := range l.p.java.out {
		rocket := 0
		switch o.id {
		case latest.ClientboundPlayAddEntity:
			rocket = 1
		case latest.ClientboundPlayRemoveEntities:
			rocket = -1
		case latest.ClientboundPlayPlayerPosition, latest.ClientboundPlayPing:
		default:
			continue
		}
		r := wire.NewReader(o.w.B)
		w := lateJava{at: l.n + l.down, ping: o.id == latest.ClientboundPlayPing}
		if w.ping {
			w.id = r.Int32()
		} else {
			w.id = r.VarInt()
		}
		if l.jitter > 0 {
			w.at += l.n * 7 / 3 % (l.jitter + 1)
		}
		if k := len(l.toCli); k > 0 {
			w.at = max(w.at, l.toCli[k-1].at)
		}
		w.rocket = rocket
		if !w.ping && rocket == 0 {
			w.pos = mgl64.Vec3{r.Float64(), r.Float64(), r.Float64()}
			w.vel = mgl64.Vec3{r.Float64(), r.Float64(), r.Float64()}
			r.Float32()
			r.Float32()
			w.flags = r.Int32()
		}
		if w.at <= l.n {
			w.at = l.n + 1
		}
		l.toCli = append(l.toCli, w)
	}
	l.p.java.out = nil
}

// serve is the server's tick.
func (l *loop) serve(pk *packet.PlayerAuthInput) {
	in := bdsInput(pk, pk.InputData)
	told := vec3f(vec64(pk.Position).Sub(mgl64.Vec3{0, eyeHeight, 0}))
	in.Client = &told
	in.Motion, l.push = l.push, nil
	in.UseModifier, in.Riptide, l.flown = l.slow, l.flown, 0
	l.since++
	at := l.p.bdsAttributes()
	if l.drops {
		l.drops = false
		return
	}
	w := l.all
	if w == nil {
		w = l.blocks()
	}
	if l.srv.BoostTicks > 0 && l.srv.Gliding {
		l.pushed = append(l.pushed, pk.Tick)
	}
	l.srv = bdsphys.Step(l.srv, &in, &at, w)
	if slices.Contains(l.rockets, pk.Tick) {
		l.rocket = pk.Tick
	}
	if pk.Tick == l.rocket {
		l.boost()
	}
	d := vec3d(l.srv.Pos).Sub(vec3d(told)).Len()
	if l.since > 2*(l.up+l.down)+3 {
		l.worst = max(l.worst, d)
	}
	l.quiet--
	switch {
	case l.quiet > 0: // at least 5 ticks from one correction to the next
	case d*d <= 1e-7:
		l.off = 0
	case d*d > 0.5 && l.since <= 2*(l.up+l.down)+3:
		// The server's own push has not reached the bridge yet.
		l.off = 0
	case d*d > 0.5 || l.since > 21 && l.off >= 10:
		l.off, l.quiet = 0, 5
		l.corrections++
		l.toUs = append(l.toUs, lateBedrock{l.n + l.up, &packet.CorrectPlayerMovePrediction{PredictionType: packet.PredictionTypePlayer,
			Position: vec32(vec3d(l.srv.Pos).Add(mgl64.Vec3{0, eyeHeight, 0})), Delta: mgl32.Vec3(l.srv.Vel), OnGround: l.srv.OnGround, Tick: pk.Tick}})
	case l.since > 21:
		l.off++
	}
	l.tail = vec3d(l.srv.Pos).Sub(mgl64.Vec3(l.cli.Pos)).Len()
	l.last = pk.Tick
	l.used(pk.Tick)
}

// fire uses a rocket that pushes that many ticks, after the last input.
func (l *loop) fire(ticks int) {
	l.p.useSent("minecraft:firework_rocket")
	l.rocket, l.rocketTicks = l.p.mv.tick, ticks
	if l.last == l.rocket {
		l.boost()
	}
}

func (l *loop) boost() {
	l.srv.BoostTicks = l.rocketTicks
	l.toUs = append(l.toUs, lateBedrock{l.n + max(l.up, 1), &packet.MovementEffect{EntityRuntimeID: l.p.rem.gd.EntityRuntimeID,
		Type: packet.MovementEffectTypeGlideBoost, Duration: int32(l.rocketTicks), Tick: l.rocket}})
}

// used starts or ends a use sent after this input.
func (l *loop) used(tick uint64) {
	if u, ok := l.uses[tick]; ok {
		if l.slow = 0; u == 1 {
			l.slow = bdsphys.UseDefault
		}
		if u > 1 {
			l.flown = uint8(u - 1)
		}
		var flags int64
		if u == 1 {
			flags = 1 << protocol.EntityDataFlagUsingItem
		}
		if u > 1 {
			flags = 1 << flagSpin
		}
		l.toUs = append(l.toUs, lateBedrock{l.n + max(l.up, 1), &packet.SetActorData{EntityRuntimeID: l.p.rem.gd.EntityRuntimeID, Tick: tick,
			EntityMetadata: protocol.EntityMetadata{protocol.EntityDataKeyFlags: flags}}})
	}
}

// use starts using an item, or lets go of it: with a trident that launches the player at that level.
func (l *loop) use(name string, riptide int) {
	m := &l.p.mv
	if l.uses == nil {
		l.uses = map[uint64]int{}
	}
	if l.using = name != ""; l.using {
		l.uses[m.tick] = 1
		l.p.useSent(name)
		if l.last == m.tick {
			l.used(m.tick)
		}
		return
	}
	l.uses[m.tick] = 0
	if riptide > 0 {
		l.uses[m.tick] = riptide + 1
		sin, cos := math.Sincos(float64(l.yaw) * math.Pi / 180)
		ps, pc := math.Sincos(float64(l.pitch) * math.Pi / 180)
		k := float64(riptide+1) * 0.75
		l.cli.Vel[0], l.cli.Vel[1], l.cli.Vel[2] = l.cli.Vel[0]-sin*pc*k, l.cli.Vel[1]-ps*k, l.cli.Vel[2]+cos*pc*k
	}
	l.p.useReleased(riptide)
	if l.last == m.tick {
		l.used(m.tick)
	}
}

func (l *loop) hit(v mgl32.Vec3) {
	o := bdsphys.Vec3(v)
	l.push, l.since = &o, 0
	l.toUs = append(l.toUs, lateBedrock{l.n + max(l.up, 1), &packet.SetActorMotion{EntityRuntimeID: l.p.rem.gd.EntityRuntimeID, Velocity: v, Tick: l.last}})
}

func (l *loop) teleport(to mgl64.Vec3) {
	l.srv.Pos, l.srv.Vel, l.srv.NoAccept, l.drops, l.since = vec3f(to), bdsphys.Vec3{}, 20, true, 0
	l.toUs = append(l.toUs, lateBedrock{l.n + max(l.up, 1), &packet.MovePlayer{EntityRuntimeID: l.p.rem.gd.EntityRuntimeID,
		Position: vec32(to.Add(mgl64.Vec3{0, eyeHeight, 0})), Mode: packet.MoveModeTeleport, Tick: l.last}})
}

// shove moves the server's player by something the bridge knows nothing of.
func (l *loop) shove(d, v bdsphys.Vec3) {
	for i := range d {
		l.srv.Pos[i] += d[i]
		l.srv.Vel[i] += v[i]
	}
	l.since = 22
}

// A teleport to where no chunks are yet, and the ones it comes from go: nothing is to be made of the time
// between, no fall either.
func TestLoopFarTeleport(t *testing.T) {
	for i := range 9 {
		lag, to := [][2]int{{0, 0}, {1, 2}, {2, 4}}[i%3], []mgl64.Vec3{{40.5, 63, 40.5}, {40.5, 60, 40.5}, {40.5, 64.5, 40.5}}[i/3]
		m := map[[3]int]string{}
		box(m, "stone", 0, 63, 0, 15, 63, 15)
		box(m, "stone", 32, 59, 32, 47, 59, 47)
		if i < 3 {
			box(m, "water", 32, 60, 32, 47, 64, 47)
		}
		l := newLoop(t, m, mgl64.Vec3{8.5, 64, 8.5}, lag[0], lag[1])
		cols := map[ChunkPos]*column{}
		for c, q := range l.p.world.cols {
			cols[c] = q
		}
		full := *l.p.world
		full.cols = cols
		l.all = &moveWorld{w: &full, pal: l.p.rem.pal, known: map[uint32]moveBlock{}}
		show := func(x int32, on bool) {
			for c, q := range cols {
				if near := c[0] >= x-1 && c[0] <= x+1; near && on {
					l.p.world.cols[c] = q
				} else if near && !on {
					delete(l.p.world.cols, c)
				}
			}
		}
		show(2, false)
		for i := range 60 {
			switch i {
			case 5:
				l.teleport(to)
			case 5 + lag[0] + 3:
				show(0, false)
			case 5 + lag[0] + 12:
				show(2, true)
			}
			l.p.releaseTeleport()
			l.step(false)
			if loopShow {
				fmt.Printf("%3d cli %.3f %.4f srv %.3f %.4f told %.3f v %.3f follow %v tp %d corr %d\n", l.n, l.cli.Pos, l.cli.Vel, l.srv.Pos, l.srv.Vel, l.p.mv.lastPos, l.p.mv.sim.srv.Vel, l.p.mv.sim.follow, l.teleports, l.corrections)
			}
		}
		fmt.Printf("far teleport to %v, lag %v: corrections %d, told off by %.4f, %d teleports, largest step %.3f, apart at the end %.3f\n", to, lag, l.corrections, l.worst, l.teleports, l.worstMove, l.tail)
		if i < 6 && (l.corrections > 0 || l.worst > 0.1) || l.corrections > 2 || l.tail > 0.06 { // into the air: it cannot know how far it falls
			t.Errorf("%v lag %v: %d corrections, told %.3f from the server's player, client %.3f at the end", to, lag, l.corrections, l.worst, l.tail)
		}
	}
}

// What the server does by itself costs a correction. It is to stay at that one.
func TestLoopSurprise(t *testing.T) {
	const f, j = keyForward, keyJump
	flat := func(m map[[3]int]string) {}
	for _, c := range []struct {
		name   string
		blocks func(m map[[3]int]string)
		from   mgl64.Vec3
		before int
		keys   byte
		sprint bool
		d, v   bdsphys.Vec3
	}{
		{"standing", flat, mgl64.Vec3{8.5, 64, 4.5}, 10, 0, false, bdsphys.Vec3{0.3, 0, 0.2}, bdsphys.Vec3{}},
		{"running", flat, mgl64.Vec3{8.5, 64, 1.5}, 12, f, true, bdsphys.Vec3{0.3, 0, -0.3}, bdsphys.Vec3{}},
		{"jumping", flat, mgl64.Vec3{8.5, 64, 1.5}, 17, f | j, true, bdsphys.Vec3{0.2, 0.1, -0.3}, bdsphys.Vec3{0, 0.1, 0}},
		{"a jump the client did not make", flat, mgl64.Vec3{8.5, 64, 4.5}, 10, 0, false, bdsphys.Vec3{0, 0.42, 0}, bdsphys.Vec3{0, 0.41, 0}},
		{"the same with the key down", flat, mgl64.Vec3{8.5, 64, 4.5}, 10, f, false, bdsphys.Vec3{0, 0.42, 0}, bdsphys.Vec3{0, 0.41, 0}},
		{"in water", func(m map[[3]int]string) {
			box(m, "stone", 0, 59, 0, 15, 59, 15)
			box(m, "water", 0, 60, 0, 15, 63, 15)
		}, mgl64.Vec3{8.5, 62, 1.5}, 20, f, false, bdsphys.Vec3{0.2, 0.2, 0}, bdsphys.Vec3{}},
		{"in powder snow", func(m map[[3]int]string) { box(m, "powder_snow", 0, 64, 0, 15, 66, 15) }, mgl64.Vec3{8.5, 64, 1.5}, 20, f, false, bdsphys.Vec3{0.2, 0.3, 0}, bdsphys.Vec3{}},
		{"in a web", func(m map[[3]int]string) { box(m, "web", 0, 64, 0, 15, 66, 15) }, mgl64.Vec3{8.5, 64, 1.5}, 20, f, false, bdsphys.Vec3{0.2, 0.3, 0}, bdsphys.Vec3{}},
		{"at a wall", func(m map[[3]int]string) { box(m, "stone", 0, 64, 7, 15, 66, 7) }, mgl64.Vec3{8.5, 64, 4.5}, 25, f, true, bdsphys.Vec3{0.2, 0, -0.3}, bdsphys.Vec3{}},
		{"on a ladder", func(m map[[3]int]string) { box(m, "stone", 7, 64, 7, 9, 80, 7); box(m, "ladder", 8, 64, 6, 8, 80, 6) }, mgl64.Vec3{8.5, 64, 5.5}, 25, f, false, bdsphys.Vec3{0, 0.4, 0}, bdsphys.Vec3{}},
	} {
		for _, lag := range [][3]int{{0, 0}, {1, 2}, {2, 4}, {1, 2, 2}} {
			m := floor("stone", 63)
			c.blocks(m)
			l := newLoop(t, m, c.from, lag[0], lag[1])
			l.jitter = lag[2]
			l.keys = c.keys
			for i := range c.before + 40 {
				if i == c.before {
					l.shove(c.d, c.v)
				}
				l.step(c.sprint)
				if loopShow {
					fmt.Printf("%3d cli %.3f %.4f srv %.3f %.4f tp %d corr %d\n", l.n, l.cli.Pos, l.cli.Vel, l.srv.Pos, l.srv.Vel, l.teleports, l.corrections)
				}
			}
			fmt.Printf("%-32s lag %v: corrections %d, %d teleports, largest step %.3f\n", c.name, lag, l.corrections, l.teleports, l.worstMove)
			if l.corrections > 1 {
				t.Errorf("%s, lag %v: %d corrections", c.name, lag, l.corrections)
			}
		}
	}
}

// Item use and Riptide: a use the bridge expects, one it only hears of, one that never was.
func TestLoopUse(t *testing.T) {
	for _, c := range []struct {
		name, item string
		water      bool
		riptide    int
		refused    bool
		rain       float32
		most       int // corrections
	}{{"a bow", "minecraft:bow", false, 0, false, 0, 0}, {"an item of a pack", "x:y", false, 0, false, 0, 0}, {"a bow without arrows", "minecraft:bow", false, 0, true, 0, 2},
		{"Riptide in water", "minecraft:trident", true, 2, false, 0, 0}, {"Riptide in rain", "minecraft:trident", false, 1, false, 1, 0},
		{"Riptide in rain not told", "minecraft:trident", false, 1, false, 0, 1}} {
		for _, lag := range [][3]int{{0, 0}, {1, 2}, {2, 4}, {1, 2, 2}} {
			m := floor("stone", 63)
			if c.water {
				box(m, "stone", 0, 55, 0, 15, 55, 47)
				box(m, "water", 0, 56, 0, 15, 63, 47)
			}
			l := newLoop(t, m, mgl64.Vec3{8.5, 64, 1.5}, lag[0], lag[1])
			l.jitter, l.keys, l.pitch = lag[2], keyForward, -20
			l.p.clock.rain = c.rain
			for i := range 70 {
				switch i {
				case 15:
					if l.use(c.item, 0); c.refused {
						l.uses, l.using, l.slow = nil, false, 0
						if len(l.toUs) > 0 {
							l.toUs = l.toUs[:len(l.toUs)-1]
						}
					}
				case 35:
					l.use("", c.riptide)
				}
				l.step(false)
				if loopShow {
					fmt.Printf("%3d cli %.3f %.4f srv %.3f %.4f tp %d corr %d\n", l.n, l.cli.Pos, l.cli.Vel, l.srv.Pos, l.srv.Vel, l.teleports, l.corrections)
				}
			}
			fmt.Printf("%-24s lag %v: corrections %d, %d teleports, largest step %.3f, apart %.3f\n", c.name, lag, l.corrections, l.teleports, l.worstMove, l.tail)
			if l.corrections > c.most {
				t.Errorf("%s, lag %v: %d corrections", c.name, lag, l.corrections)
			}
		}
	}
}

func box(m map[[3]int]string, name string, x0, y0, z0, x1, y1, z1 int) {
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			for z := z0; z <= z1; z++ {
				m[[3]int{x, y, z}] = name
			}
		}
	}
}

func TestLoop(t *testing.T) {
	type part struct {
		ticks  int
		keys   byte
		sprint bool
		yaw    float32
		do     func(l *loop)
	}
	const f, j, s = keyForward, keyJump, keyShift
	fly := func(l *loop) {
		l.p.self.mode, l.p.self.mayFly = GameCreative, true
		if !l.p.self.flying {
			l.p.self.flying, l.p.mv.flyChange = true, 1
		}
	}
	for _, c := range []struct {
		name   string
		blocks func(m map[[3]int]string)
		from   mgl64.Vec3
		parts  []part
	}{
		{"run and jump", func(m map[[3]int]string) {}, mgl64.Vec3{8.5, 64, 1.5}, []part{{10, 0, false, 0, nil}, {15, f, true, 0, nil}, {25, f | j, true, 10, nil}, {15, f, false, 0, nil}}},
		{"into a corner", func(m map[[3]int]string) { box(m, "stone", 9, 64, 6, 9, 66, 15) }, mgl64.Vec3{8.2, 64, 3.5}, []part{{5, 0, false, 0, nil}, {40, f, true, -35, nil}}},
		{"a chest", func(m map[[3]int]string) { m[[3]int{8, 64, 8}] = "chest" }, mgl64.Vec3{8.5, 64, 4.5}, []part{{5, 0, false, 0, nil}, {30, f, true, 0, nil}, {20, f | j, false, 0, nil}, {15, 0, false, 0, nil}}},
		{"up a ladder", func(m map[[3]int]string) {
			box(m, "stone", 7, 64, 9, 9, 70, 9)
			box(m, "ladder", 8, 64, 8, 8, 70, 8)
		}, mgl64.Vec3{8.5, 64, 5.5}, []part{{5, 0, false, 0, nil}, {50, f, false, 0, nil}, {15, s, false, 0, nil}, {30, 0, false, 0, nil}}},
		{"out of a pool", func(m map[[3]int]string) { box(m, "water", 2, 60, 2, 13, 63, 8); box(m, "stone", 2, 59, 2, 13, 59, 8) }, mgl64.Vec3{8.5, 64, 11.5},
			[]part{{5, 0, false, 0, nil}, {30, f, false, 180, nil}, {40, f | j, false, 0, nil}, {20, f, false, 0, nil}}},
		{"webs", func(m map[[3]int]string) { box(m, "web", 6, 64, 6, 10, 65, 7) }, mgl64.Vec3{8.5, 64, 3.5}, []part{{5, 0, false, 0, nil}, {70, f, true, 0, nil}}},
		{"soul sand and honey", func(m map[[3]int]string) {
			box(m, "soul_sand", 0, 63, 4, 15, 63, 7)
			box(m, "honey_block", 0, 63, 8, 15, 63, 11)
		}, mgl64.Vec3{8.5, 64, 1.5},
			[]part{{5, 0, false, 0, nil}, {40, f, false, 0, nil}, {40, f | j, true, 0, nil}}},
		{"slime", func(m map[[3]int]string) { box(m, "slime", 0, 63, 5, 15, 63, 15) }, mgl64.Vec3{8.5, 64, 3.5}, []part{{5, 0, false, 0, nil}, {40, f | j, false, 0, nil}, {20, 0, false, 0, nil}}},
		{"powder snow", func(m map[[3]int]string) { box(m, "powder_snow", 5, 64, 6, 11, 65, 10) }, mgl64.Vec3{8.5, 64, 4.5}, []part{{5, 0, false, 0, nil}, {60, f, false, 0, nil}}},
		{"sneaking off an edge", func(m map[[3]int]string) { box(m, "air", 0, 63, 6, 15, 63, 15) }, mgl64.Vec3{8.5, 64, 4.5}, []part{{5, 0, false, 0, nil}, {40, f | s, false, 0, nil}, {10, f, false, 0, nil}}},
		{"flying", func(m map[[3]int]string) { box(m, "stone", 0, 64, 9, 15, 67, 9) }, mgl64.Vec3{8.5, 64, 2.5}, []part{{5, 0, false, 0, nil}, {10, j, false, 0, fly}, {30, f, true, 0, nil}, {15, 0, false, 0, nil}, {10, s, false, 0, nil}}},
		{"a hit", func(m map[[3]int]string) {}, mgl64.Vec3{8.5, 64, 4.5}, []part{{25, 0, false, 0, nil}, {40, 0, false, 0, func(l *loop) { l.hit(mgl32.Vec3{0, 0.4, 0.4}) }}}},
		{"a hit while running", func(m map[[3]int]string) {}, mgl64.Vec3{8.5, 64, 1.5}, []part{{12, f, true, 0, nil}, {45, f, true, 0, func(l *loop) { l.hit(mgl32.Vec3{0.2, 0.4, -0.4}) }}}},
		{"a teleport while running", func(m map[[3]int]string) {}, mgl64.Vec3{8.5, 64, 1.5}, []part{{12, f, true, 0, nil}, {25, f, true, 0, func(l *loop) { l.teleport(mgl64.Vec3{4.5, 64, 3.5}) }}}},
		{"a teleport into the air", func(m map[[3]int]string) {}, mgl64.Vec3{8.5, 64, 1.5}, []part{{12, 0, false, 0, nil}, {35, f, false, 0, func(l *loop) { l.teleport(mgl64.Vec3{4.5, 68, 3.5}) }}}},
	} {
		for _, lag := range [][3]int{{0, 0}, {1, 2}, {2, 4}, {1, 2, 2}} {
			t.Run(fmt.Sprintf("%s/%d-%d-%d", c.name, lag[0], lag[1], lag[2]), func(t *testing.T) {
				m := floor("stone", 63)
				box(m, "stone", 0, 63, 0, 15, 63, 15)
				c.blocks(m)
				for at, n := range m {
					if n == "air" {
						delete(m, at)
					}
				}
				l := newLoop(t, m, c.from, lag[0], lag[1])
				l.jitter = lag[2]
				for _, q := range c.parts {
					if q.do != nil {
						q.do(l)
					}
					l.keys, l.yaw = q.keys, q.yaw
					for range q.ticks {
						l.step(q.sprint)
						if loopShow {
							fmt.Printf("%3d cli %.3f %.4f srv %.3f %.4f tp %d corr %d\n", l.n, l.cli.Pos, l.cli.Vel, l.srv.Pos, l.srv.Vel, l.teleports, l.corrections)
						}
					}
				}
				fmt.Printf("%-28s lag %d-%d: corrections %d, told off by %.4f, %3d teleports, largest step %.3f, apart at the end %.3f\n",
					c.name, lag[0], lag[1], l.corrections, l.worst, l.teleports, l.worstMove, l.tail)
				if l.corrections > 0 || l.worst > 0.01 {
					t.Errorf("%d corrections, told %.4f from the server's player", l.corrections, l.worst)
				}
			})
		}
	}
}

var loopShow = os.Getenv("LOOP_SHOW") != ""

func movePacket(o *wire.Writer, pos mgl64.Vec3, yaw, pitch float32) {
	o.Float64(pos[0])
	o.Float64(pos[1])
	o.Float64(pos[2])
	o.Float32(yaw)
	o.Float32(pitch)
	o.Byte(0)
}

// Hits one after the other, some of them in the tick one of the two players lands in: the client flies on by
// itself, it is not put forward to where the server's player is.
func TestLoopCombo(t *testing.T) {
	for _, c := range []struct {
		name string
		keys byte
		hit  mgl32.Vec3
		wall bool
	}{{"running", keyForward, mgl32.Vec3{0, 0.4, -0.35}, false}, {"standing", 0, mgl32.Vec3{0, 0.4, -0.35}, false},
		{"from the side", keyForward, mgl32.Vec3{0.2, 0.36, -0.25}, false}, {"jumping", keyForward | keyJump, mgl32.Vec3{0, 0.4, -0.35}, false},
		{"at a wall", keyForward, mgl32.Vec3{0, 0.4, -0.35}, true}} {
		for _, lag := range [][3]int{{0, 0}, {1, 0}, {1, 1}, {1, 2}, {2, 4}} {
			worst, corrections := 0.0, 0
			for every := 10; every <= 15; every++ {
				m := map[[3]int]string{}
				box(m, "stone", 0, 63, 0, 31, 63, 63)
				if c.wall {
					box(m, "stone", 0, 64, 28, 31, 67, 28)
				}
				l := newLoop(t, m, mgl64.Vec3{8.5, 64, 30.5}, lag[0], lag[1])
				for i := range 20 + 8*every + 60 {
					if i >= 20 && i < 20+8*every && (i-20)%every == 0 {
						l.hit(c.hit)
					}
					runs := i > 22 && i < 20+8*every+30
					l.keys = 0
					if runs {
						l.keys = c.keys
					}
					l.step(runs && c.keys != 0)
					if loopShow {
						fmt.Printf("%3d cli %.3f %.4f srv %.3f %.4f tp %d corr %d\n", l.n, l.cli.Pos, l.cli.Vel, l.srv.Pos, l.srv.Vel, l.teleports, l.corrections)
					}
				}
				worst, corrections = max(worst, l.worstMove), corrections+l.corrections
				if l.tail > 0.1 {
					t.Errorf("%s, every %d, lag %v: %.3f apart in the end", c.name, every, lag, l.tail)
				}
			}
			fmt.Printf("combo %-14s lag %v: corrections %d, largest step %.3f\n", c.name, lag, corrections, worst)
			if worst > 0.2 || corrections > 0 {
				t.Errorf("%s, lag %v: moved by %.2f, %d corrections", c.name, lag, worst, corrections)
			}
		}
	}
}

// Turning, starting and stopping on soul sand and honey: both players lose speed at the same rate there, so the
// client is not pushed along.
func TestLoopPaceTurn(t *testing.T) {
	for _, ground := range []string{"soul_sand", "honey_block"} {
		for _, lag := range [][2]int{{0, 0}, {1, 1}, {2, 4}} {
			m := map[[3]int]string{}
			box(m, ground, 0, 63, 0, 47, 63, 47)
			l := newLoop(t, m, mgl64.Vec3{24.5, 64, 24.5}, lag[0], lag[1])
			for i := range 200 {
				l.keys = 0
				if i%50 < 40 {
					l.keys = keyForward
				}
				l.yaw = float32(i * 4)
				l.step(false)
			}
			fmt.Printf("turning on %-12s lag %v: %d teleports, largest %.3f\n", ground, lag, l.teleports, l.worstMove)
			if l.teleports > 30 || l.corrections > 0 {
				t.Errorf("%s, lag %v: %d teleports, %d corrections", ground, lag, l.teleports, l.corrections)
			}
		}
	}
}

// On honey, soul sand, with an item in use and on a diagonal the client walks as fast as the server's player by
// itself: it is moved when that begins and ends, not every tick.
func TestLoopPace(t *testing.T) {
	for _, c := range []struct {
		name, ground string
		keys         byte
		sprint, eat  bool
		most         int // teleports
	}{
		{"stone", "stone", keyForward, false, false, 0}, {"stone, sprinting", "stone", keyForward, true, false, 2},
		{"stone, diagonal", "stone", keyForward | keyLeft, false, false, 8}, {"stone, sneaking diagonal", "stone", keyForward | keyLeft | keyShift, false, false, 8},
		{"honey", "honey_block", keyForward, false, false, 12}, {"soul sand", "soul_sand", keyForward, false, false, 12},
		{"honey, sprinting", "honey_block", keyForward, true, false, 12}, {"eating", "stone", keyForward, false, true, 12},
		{"eating, diagonal", "stone", keyForward | keyRight, false, true, 12}, {"eating on soul sand", "soul_sand", keyForward, false, true, 16},
	} {
		for _, lag := range [][2]int{{0, 0}, {1, 1}, {2, 4}} {
			m := map[[3]int]string{}
			box(m, "stone", 0, 63, 0, 31, 63, 63)
			box(m, c.ground, 0, 63, 8, 31, 63, 63)
			l := newLoop(t, m, mgl64.Vec3{12.5, 64, 4.5}, lag[0], lag[1])
			l.keys = c.keys
			for i := range 110 {
				if c.eat && i == 20 {
					l.use("minecraft:apple", 0)
				}
				l.step(c.sprint && !l.using)
				if loopShow {
					fmt.Printf("%3d cli %.3f %.4f srv %.3f %.4f tp %d pace %.4f\n", l.n, l.cli.Pos, l.cli.Vel, l.srv.Pos, l.srv.Vel, l.teleports, 1+l.p.mv.pace.off)
				}
			}
			fmt.Printf("pace %-26s lag %v: %d teleports, largest %.3f, %d corrections, apart %.4f, pace %.4f\n", c.name, lag, l.teleports, l.worstMove, l.corrections, l.tail, 1+l.p.mv.pace.off)
			if l.teleports > c.most || l.corrections > 0 {
				t.Errorf("%s, lag %v: %d teleports, %d corrections", c.name, lag, l.teleports, l.corrections)
			}
		}
	}
}

// Hits right after a slowed walk, or during it: the pace of that walk does not go into the fight.
func TestLoopComboPace(t *testing.T) {
	for _, c := range []struct {
		name       string
		before     byte
		eat, still bool // eats before the hits; stands between
		eats       bool // and goes on during them
	}{{"sneaked", keyForward | keyLeft | keyShift, false, true, false}, {"sneaked, no stop", keyForward | keyLeft | keyShift, false, false, false},
		{"ate", keyForward, true, true, false}, {"ate, no stop", keyForward, true, false, false}, {"eating", keyForward, true, false, true}} {
		for _, lag := range [][2]int{{0, 0}, {1, 1}, {2, 4}} {
			worst, corrections := 0.0, 0
			for every := 10; every <= 13; every++ {
				m := map[[3]int]string{}
				box(m, "stone", 0, 63, 0, 31, 63, 63)
				l := newLoop(t, m, mgl64.Vec3{8.5, 64, 20.5}, lag[0], lag[1])
				const from = 60
				for i := range from + 8*every + 60 {
					switch {
					case i < 45:
						l.keys = c.before
					case i < from && c.still:
						l.keys = 0
					case i < from+8*every+30:
						l.keys = keyForward
					default:
						l.keys = 0
					}
					if c.eat && i == 10 {
						l.use("minecraft:apple", 0)
					}
					if i == 45 && c.eat && !c.eats {
						l.use("", 0)
					}
					if i >= from && i < from+8*every && (i-from)%every == 0 {
						l.hit(mgl32.Vec3{0, 0.4, -0.35})
					}
					if i == from {
						l.worstMove = 0
					}
					l.step(i >= from && i < from+8*every+30 && !c.eats)
					if loopShow {
						fmt.Printf("%3d cli %.3f %.4f srv %.3f %.4f tp %d pace %.4f\n", l.n, l.cli.Pos, l.cli.Vel, l.srv.Pos, l.srv.Vel, l.teleports, p1(l))
					}
				}
				worst, corrections = max(worst, l.worstMove), corrections+l.corrections
			}
			fmt.Printf("combo after %-17s lag %v: corrections %d, largest step %.3f\n", c.name, lag, corrections, worst)
			// Farther away the first hit is there before the pace is back.
			if most := 0.15 + 0.03*float64(lag[0]+lag[1]); worst > most || corrections > 0 {
				t.Errorf("%s, lag %v: moved by %.2f, %d corrections", c.name, lag, worst, corrections)
			}
		}
	}
}

func p1(l *loop) float64 { return 1 + l.p.mv.pace.off }

// The pace goes to the client as its walking speed and, for the field of view, in the abilities. A player that may
// fly gets none: the abilities would undo a flight just begun.
func TestPacePackets(t *testing.T) {
	for _, flies := range []bool{false, true} {
		p, _ := blockPlayer(t, floor("honey_block", 63))
		p.self.speed, p.self.mayFly = 0.1, flies
		p.mv.reset(mgl64.Vec3{8.5, 63.9375, 8.5}, 0, 0)
		var speed, walk []float64
		for i := range 6 {
			p.java.out = nil
			tick(t, p, keyForward, mgl64.Vec3{8.5, 63.9375, 8.5 + float64(i)*0.05}, 0, 0, true)
			for _, o := range p.java.out {
				r := wire.NewReader(o.w.B)
				switch o.id {
				case latest.ClientboundPlayUpdateAttributes:
					r.VarInt()
					r.VarInt()
					r.VarInt()
					speed = append(speed, r.Float64())
				case latest.ClientboundPlayPlayerAbilities:
					r.Byte()
					r.Float32()
					walk = append(walk, float64(r.Float32()))
				}
			}
		}
		if flies && len(speed)+len(walk) > 0 {
			t.Errorf("may fly: speeds %v, abilities %v", speed, walk)
		}
		if !flies && (len(speed) != 1 || len(walk) != 1 || math.Abs(speed[0]-0.0422) > 1e-3 || math.Abs(speed[0]-walk[0]) > 1e-6) {
			t.Errorf("speeds %v, abilities %v", speed, walk)
		}
	}
}

// A switch to another server in full motion, with another world there. The new server's player goes on with the speed it
// was saved with, which nobody tells. Its blocks come some ticks later. Nothing of the old server is to stay.
func TestLoopSwitch(t *testing.T) {
	type change struct {
		name   string
		ground string
		to     mgl64.Vec3
		vel    bdsphys.Vec3
		shown  int // ticks until the blocks are there
		later  int // and from then until the client has them
	}
	cases := []change{
		{"at rest", "stone", mgl64.Vec3{8.5, 60, 8.5}, bdsphys.Vec3{0, restFall, 0}, 8, 0},
		{"in a jump", "stone", mgl64.Vec3{8.5, 61.17, 8.5}, bdsphys.Vec3{0, -0.1, 0.27}, 8, 0},
		{"in a jump, slow", "stone", mgl64.Vec3{8.5, 61.17, 8.5}, bdsphys.Vec3{0, -0.1, 0.27}, 20, 0},
		{"onto honey", "honey_block", mgl64.Vec3{8.5, 61, 8.5}, bdsphys.Vec3{0, -0.1, 0.2}, 8, 0},
	}
	// The server's word comes for any of the inputs that waited, the last one too.
	for shown := 2; shown < 20; shown++ {
		cases = append(cases, change{fmt.Sprintf("in a jump, %d and 20", shown), "stone", mgl64.Vec3{8.5, 61.17, 8.5}, bdsphys.Vec3{0, -0.1, 0.27}, shown, 20})
	}
	for _, c := range cases {
		for _, lag := range [][2]int{{0, 0}, {1, 1}, {2, 4}} {
			old := map[[3]int]string{}
			box(old, "stone", 0, 63, 0, 47, 63, 47)
			l := newLoop(t, old, mgl64.Vec3{8.5, 64, 8.5}, lag[0], lag[1])
			p := l.p
			m := &p.mv
			l.keys = keyForward | keyJump
			for range 25 {
				l.step(true)
			}
			m.gliding, m.use.srv, m.use.cli = true, true, true // whatever it was at
			l.hit(mgl32.Vec3{0.4, 0.4, 0})
			l.step(true)

			next := map[[3]int]string{}
			box(next, c.ground, 0, 59, 0, 47, 59, 47)
			other, _ := blockPlayer(t, next)
			for _, q := range other.world.cols {
				q.sent = true
			}
			rem := other.rem
			rem.p = p
			rem.gd.PlayerPosition = vec32(c.to.Add(mgl64.Vec3{0, eyeHeight, 0}))
			l.toSrv, l.toUs, l.push, l.uses, l.slow, l.off, l.since = nil, nil, nil, nil, 0, 0, 0
			p.cmds = newCommands(p)
			p.enterRemote(rem, false)
			l.take = func() (out []*packet.PlayerAuthInput) {
				for _, pk := range rem.testOut {
					if in, ok := pk.(*packet.PlayerAuthInput); ok {
						out = append(out, in)
					}
				}
				rem.testOut = nil
				return
			}
			p.javaLoaded, p.self.mode = true, GameSurvival
			l.all = &moveWorld{w: other.world, pal: p.rem.pal, known: map[uint32]moveBlock{}}
			l.srv = bdsphys.State{Pos: vec3f(c.to), Vel: c.vel, Width: 0.6, Height: 1.8, NoAccept: 20}
			l.cli = javaphys.State{Pos: l.cli.Pos}
			l.keys, l.teleports, l.corrections, l.worstMove = 0, 0, 0, 0
			for i := range 70 {
				if i == c.shown {
					for at, q := range other.world.cols {
						q.sent = false
						p.world.cols[at] = q
					}
				}
				if i == c.shown+c.later {
					for _, q := range other.world.cols {
						q.sent = true
					}
					l.worstMove = 0 // what was on its way from the old server does not count
				}
				p.releaseTeleport()
				if i > 45 {
					l.keys = keyForward
				}
				l.step(false)
				if loopShow {
					fmt.Printf("%3d cli %.3f %.4f srv %.3f %.4f sim %.3f follow %v tp %d corr %d\n", i, l.cli.Pos, l.cli.Vel, l.srv.Pos, l.srv.Vel, m.sim.srv.Pos, m.sim.follow, l.teleports, l.corrections)
				}
				if m.gliding || m.use.srv || m.use.cli || m.sim.arc > 0 {
					t.Fatalf("%s: something of the old server is left", c.name)
				}
			}
			still := math.Abs(l.tail - float64(lag[0])*0.2159*boolf(c.ground == "stone"))
			fmt.Printf("switch %-20s lag %v: %d corrections, %d teleports, largest relative step %.3f, apart %.3f\n", c.name, lag, l.corrections, l.teleports, l.worstMove, l.tail)
			most := 0.15
			if lag[0] > 1 && c.ground == "honey_block" {
				most = 0.3 // walking on, the client is on the honey before its pace there is known
			}
			if l.worstMove > most || l.corrections > 1 || still > 0.15 {
				t.Errorf("%s, lag %v: moved by %.3f, %d corrections, %.3f apart", c.name, lag, l.worstMove, l.corrections, l.tail)
			}
		}
	}
}

func boolf(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// A flight on an elytra in survival mode: opened by the second press of the jump key, landed, opened again.
// The server opens it by its own rule, from the key alone.
func TestLoopGlide(t *testing.T) {
	for _, c := range []struct {
		name string
		mode int32
		off  int // the tick the elytra comes off in
		tap  int // and that of another press
	}{{"survival", GameSurvival, 0, 0}, {"survival, another press", GameSurvival, 0, 60}, {"creative", GameCreative, 0, 60},
		{"elytra off", GameSurvival, 60, 0}, {"rocket", GameSurvival, 0, 0}} {
		for _, lag := range [][2]int{{0, 0}, {1, 1}, {2, 4}} {
			m := map[[3]int]string{}
			box(m, "stone", 0, 63, 0, 15, 63, 140)
			l := newLoop(t, m, mgl64.Vec3{8.5, 64, 2.5}, lag[0], lag[1])
			p := l.p
			for x := int32(-1); x <= 3; x++ { // room to fly on
				for z := int32(4); z <= 9; z++ {
					if at := (ChunkPos{x, z}); p.world.cols[at] == nil {
						p.world.cols[at] = &column{c: chunk.New(p.world.reg, p.world.r)}
					}
					p.world.cols[ChunkPos{x, z}].sent = true
				}
			}
			p.self.mode = c.mode
			p.win = newWindows(p)
			p.rem.gd.Items = append(p.rem.gd.Items, protocol.ItemEntry{Name: "minecraft:elytra", RuntimeID: 21})
			slot := slotKey{protocol.ContainerArmor, 1}
			p.win.auth[slot] = protocol.ItemInstance{StackNetworkID: 1, Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: 21}, Count: 1}}
			l.pitch = 10
			start := mgl64.Vec3{8.5, 84, 2.5}
			l.cli.Pos, l.cli.OnGround, l.said = javaphys.Vec3(start), false, start
			l.srv.Pos, l.srv.OnGround = vec3f(start), false
			p.mv.reset(start, 0, 0)
			p.mv.sim.cli.OnGround, p.mv.sim.srv.OnGround, p.mv.onGround = false, false, false
			opened, folded, glided, told := 0, 0, 0, []int(nil)
			for i := range 170 {
				key := i == 8 || c.tap != 0 && i == c.tap || c.off == 0 && c.tap == 0 && (i == 130 || i == 136)
				if l.keys = 0; key {
					l.keys = keyJump
				}
				if c.off != 0 && i == c.off {
					p.win.auth[slot] = protocol.ItemInstance{}
				}
				// The client opens it by itself and says so.
				if key && !l.cli.OnGround && !l.cli.Gliding && c.off == 0 || i == 8 {
					l.cli.Gliding = true
					javaIn(t, p, latest.ServerboundPlayPlayerCommand, func(w *wire.Writer) {
						w.VarInt(1)
						w.VarInt(latest.PlayerCommandStartFallFlying)
						w.VarInt(0)
					})
				}
				if c.name == "rocket" { // used after input 20, it pushes 25 ticks
					const id, ticks = 77, 25
					switch i {
					case 20 + 1:
						l.fire(ticks)
					case 20 + 1 + lag[0] + lag[1] + 1:
						p.mv.rocket, p.ents.shown[id] = id, &entity{}
						l.cli.BoostTicks = ticks
					case 20 + 1 + lag[0] + lag[1] + 1 + ticks:
						delete(p.ents.shown, id)
					}
				}
				was := p.mv.gliding
				take := l.take
				l.take = func() []*packet.PlayerAuthInput {
					out := take()
					for _, in := range out {
						opened += int(boolf(in.InputData.Load(packet.InputFlagStartGliding)))
						folded += int(boolf(in.InputData.Load(packet.InputFlagStopGliding)))
						if in.InputData.Load(packet.InputFlagStartGliding) && !in.InputData.Load(packet.InputFlagJumping) {
							t.Errorf("%s: StartGliding without the jump key", c.name)
						}
					}
					return out
				}
				l.step(false)
				l.take = take
				if was && !p.mv.gliding {
					told = append(told, i+lag[1])
				}
				for _, at := range told {
					if at == i {
						l.cli.Gliding = false
					}
				}
				if l.srv.Gliding {
					glided++
				}
				if loopShow {
					fmt.Printf("%3d cli %.3f %.4f %v srv %.3f %.4f %v tp %d corr %d\n", i, l.cli.Pos, l.cli.Vel, l.cli.Gliding, l.srv.Pos, l.srv.Vel, l.srv.Gliding, l.teleports, l.corrections)
				}
			}
			fmt.Printf("glide %-24s lag %v: %d ticks, opened %d, folded %d, %d corrections, %d teleports, largest step %.3f, apart %.3f\n", c.name, lag, glided, opened, folded, l.corrections, l.teleports, l.worstMove, l.tail)
			corrections, step := 0, 0.35
			if c.off != 0 && lag[0]+lag[1] > 0 {
				corrections, step = 2, 1.2 // the bridge hears of it later than the server
			}
			if c.name == "rocket" {
				step = 1.7 // its push reaches the client that much later
			}
			if glided < 40 || opened != folded || l.corrections > corrections || l.worstMove > step || l.tail > 0.1 {
				t.Errorf("%s, lag %v", c.name, lag)
			}
		}
	}
}
