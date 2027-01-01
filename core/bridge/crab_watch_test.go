package bridge

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func flagged() map[string]int {
	m := map[string]int{}
	for _, f := range NewFlags() {
		m[f.Check]++
	}
	return m
}

// The clock of a client: normal with a jumping ping, hung, slow, and changed ones.
func TestTimer(t *testing.T) {
	flagged()
	for _, c := range []struct {
		name   string
		every  time.Duration
		jitter time.Duration
		hang   int // ticks that come at once after a gap
		want   bool
	}{{"normal", clientTick, 0, 0, false}, {"jumping ping", clientTick, 250 * time.Millisecond, 0, false}, {"hung for 2 s", clientTick, 20 * time.Millisecond, 40, false},
		{"hung for 12 s", clientTick, 0, 240, false}, {"slow computer", 80 * time.Millisecond, 30 * time.Millisecond, 0, false}, {"1% off", 49500 * time.Microsecond, 0, 0, false},
		{"1.1 times", clientTick * 10 / 11, 0, 0, true}, {"1.1 times, jumping ping", clientTick * 10 / 11, 100 * time.Millisecond, 0, true}, {"2 times", clientTick / 2, 0, 0, true}} {
		p, _ := blockPlayer(t, floor("stone", 63))
		now := time.Unix(1800000000, 0)
		p.watch.clock = func() time.Time { return now }
		r := rand.New(rand.NewPCG(1, 2))
		start, last, held := now, now, 0
		for i := range 1200 {
			at := start.Add(time.Duration(i) * c.every)
			if c.hang > 0 && i%400 >= 100 && i%400 < 100+c.hang {
				at = start.Add(time.Duration(i-i%400+100+c.hang) * c.every)
			}
			at = at.Add(time.Duration(r.Int64N(int64(c.jitter) + 1)))
			if at.Before(last) {
				at = last
			}
			now, last = at, at
			if p.runsAhead() {
				held++
			}
		}
		got := flagged()
		fmt.Printf("timer %-24s flagged %v, %d of 1200 ticks held back\n", c.name, got, held)
		if (got[checkTimer] > 0) != c.want || !c.want && held > 0 {
			t.Errorf("%s: flagged %v, %d held back", c.name, got, held)
		}
	}
}

func hitter(t *testing.T) (*Player, *entity, *time.Time) {
	p, _ := blockPlayer(t, floor("stone", 63))
	now := time.Unix(1800000000, 0)
	p.watch.clock = func() time.Time { return now }
	p.javaPing.samples = []time.Duration{60 * time.Millisecond}
	p.mv.reset(mgl64.Vec3{8.5, 64, 8.5}, 0, 0)
	e := &entity{rid: 7, id: 7, t: entityType{kind: entPlayer | entLiving}, pos: mgl64.Vec3{8.5, 64, 11}}
	p.ents.shown[7], p.ents.byJava[7] = e, e
	return p, e, &now
}

func hits(p *Player, t *testing.T) bool {
	p.rem.testOut = nil
	javaIn(t, p, latest.ServerboundPlayAttack, func(w *wire.Writer) { w.VarInt(7) })
	for _, pk := range p.rem.testOut {
		if _, ok := pk.(*packet.InventoryTransaction); ok {
			return true
		}
	}
	return false
}

func TestHitChecks(t *testing.T) {
	flagged()
	for _, c := range []struct {
		name    string
		away    float64
		yaw     float32
		runs    float64 // blocks a tick the other one runs off at
		flag    string
		counted bool
	}{{"close", 1, 0, 0, "", true}, {"at 3 blocks", 3.3, 0, 0, "", true}, {"after a runner", 3.0, 0, 0.28, "", true}, {"looking a little off", 2.5, 20, 0, "", true},
		{"at 3.8 blocks", 4.1, 0, 0, checkReach, true}, {"at 5 blocks", 5.3, 0, 0, checkReach, false}, {"behind the back", 2.5, 180, 0, checkAura, true}} {
		p, e, now := hitter(t)
		counted := true
		for i := range 40 {
			*now = now.Add(600 * time.Millisecond)
			e.trail = nil
			p.mv.yaw = c.yaw
			for k := range 12 { // where the client saw it is 5 ticks old
				p.moveEntity(e, mgl64.Vec3{8.5, 64, 8.5 + c.away + c.runs*float64(k-6)}, 0, 0, 0, true, false)
				*now = now.Add(clientTick)
			}
			counted = hits(p, t) && counted
			p.watchAims()
			_ = i
		}
		got := flagged()
		fmt.Printf("hit %-22s flagged %v, counted %v\n", c.name, got, counted)
		if len(got) > 0 != (c.flag != "") || c.flag != "" && got[c.flag] == 0 || counted != c.counted {
			t.Errorf("%s: flagged %v, counted %v", c.name, got, counted)
		}
	}
	// Switched to telling only, the same hit counts; switched off nothing is said.
	javaModules.set = map[string]string{modGuardDoes: guardTells}
	defer func() { javaModules.set = nil }()
	p, _, _ := hitter(t)
	p.ents.shown[7].pos[2] = 8.5 + 6
	if !hits(p, t) {
		t.Error("only telling, a hit was dropped")
	}
	javaModules.set[modGuard] = "off"
	for range 20 {
		hits(p, t)
	}
	if got := flagged(); len(got) > 0 {
		t.Errorf("switched off: %v", got)
	}
}

// Changed movement: faster than the keys allow, and hanging in the air.
func TestRunChecks(t *testing.T) {
	setOption(t, "movement", "relaxed")
	for _, c := range []struct {
		name       string
		fast, hold bool
		want       string
	}{{"honest", false, false, ""}, {"speed", true, false, checkSpeed}, {"flying", false, true, checkFly}} {
		flagged()
		m := map[[3]int]string{}
		box(m, "stone", -16, 63, -16, 63, 63, 63)
		l := newLoop(t, m, mgl64.Vec3{24.5, 64, 4.5}, 1, 2)
		got := map[string]int{}
		for i := range 2400 {
			l.keys = keyForward
			if i%150 == 149 {
				l.yaw += 180
			}
			if i%40 == 10 {
				l.keys |= keyJump
			}
			if c.fast && i%2 == 0 && !l.p.mv.away() {
				d := lookVec(l.yaw, 0)
				l.cli.Pos[0] += d[0] * 0.3
				l.cli.Pos[2] += d[2] * 0.3
			}
			if c.hold && i%40 > 14 && !l.cli.OnGround {
				l.cli.Vel[1] = 0.078 // the fall of a tick taken back
			}
			l.step(true)
			for k, n := range flagged() {
				got[k] += n
			}
		}
		fmt.Printf("run %-8s flagged %v\n", c.name, got)
		if c.want == "" && len(got) > 0 || c.want != "" && got[c.want] == 0 {
			t.Errorf("%s: flagged %v", c.name, got)
		}
	}
}

func TestBlockChecks(t *testing.T) {
	flagged()
	p, _, now := hitter(t)
	for range 30 {
		*now = now.Add(300 * time.Millisecond)
		if !p.watchBlock(protocol.BlockPos{8, 63, 12}, true) {
			t.Fatal("a block in reach was refused")
		}
	}
	if got := flagged(); len(got) > 0 {
		t.Errorf("in reach: %v", got)
	}
	refused := 0
	for range 30 {
		*now = now.Add(300 * time.Millisecond)
		if !p.watchBlock(protocol.BlockPos{8, 63, 17}, true) {
			refused++
		}
	}
	if got := flagged(); got[checkBlockReach] == 0 || refused != 30 {
		t.Errorf("out of reach: %v, %d refused", got, refused)
	}
	for range 4 {
		*now = now.Add(time.Second)
		for range 30 {
			p.watchBlock(protocol.BlockPos{8, 63, 9}, true)
		}
	}
	if got := flagged(); got[checkFastBreak] == 0 {
		t.Errorf("30 blocks at once: %v", got)
	}
}

// blockSent is the state the client was last told for a block by block_update, 0 without.
func blockSent(p *Player, pos cube.Pos) (state int32) {
	var w wire.Writer
	w.Position(pos[0], pos[1], pos[2])
	for _, o := range p.java.out {
		if o.id == latest.ClientboundPlayBlockUpdate && string(o.w.B[:8]) == string(w.B) {
			r := wire.NewReader(o.w.B[8:])
			state = r.VarInt()
		}
	}
	return state
}

func TestHiddenOres(t *testing.T) {
	m := map[[3]int]string{}
	box(m, "stone", 0, 50, 0, 15, 63, 15)
	deep, open, edge := cube.Pos{8, 55, 8}, cube.Pos{8, 63, 3}, cube.Pos{15, 55, 8}
	for _, at := range []cube.Pos{deep, open, edge, deep.Add(cube.Pos{0, -1, 0})} {
		m[[3]int(at)] = "diamond_ore"
	}
	p, _ := blockPlayer(t, m)
	w := p.world
	col := w.cols[ChunkPos{0, 0}]
	stone, _ := w.pal.Lookup("minecraft:stone", map[string]any{})
	ore, _ := w.pal.Lookup("minecraft:diamond_ore", map[string]any{})
	told := func(at cube.Pos) uint32 { b, _ := w.Block(at); return w.disguise(b, at) }
	if told(deep) != stone || told(deep.Add(cube.Pos{0, -1, 0})) != stone || told(edge) != stone {
		t.Fatal("a closed-in ore is told")
	}
	if told(open) != ore {
		t.Fatal("an ore in the open is hidden")
	}
	if err := p.sendColumn(ChunkPos{0, 0}, col); err != nil {
		t.Fatal(err)
	}
	if !col.blind {
		t.Error("sent without its neighbours and not noted")
	}
	java, _ := w.pal.JavaFor(p.ver())
	seen := 0
	for _, v := range p.col.Sections[(55-dimMinY(p.javaDim))>>4].Blocks {
		if v == java[ore] {
			seen++
		}
	}
	if seen != 1 {
		t.Fatalf("the chunk has %d ores in it, want the one in the open", seen)
	}
	col.sent = true
	// Somebody digs next to it: shown.
	p.java.out = nil
	beside := deep.Add(cube.Pos{1, 0, 0})
	p.updateBlocks([]blockChange{{protocol.BlockPos{int32(beside[0]), int32(beside[1]), int32(beside[2])}, p.rem.pal.IndexToServer(w.pal.Air), 0}})
	if got := blockSent(p, deep); uint32(got) != java[ore] {
		t.Errorf("dug free: the client was told %d, want %d", got, java[ore])
	}
	if got := blockSent(p, deep.Add(cube.Pos{0, -1, 0})); got != 0 {
		t.Error("the one behind it is still closed in and was told")
	}
	// The player starts on a block that can be seen: what is behind it comes at once. On one that cannot: nothing.
	hid := cube.Pos{5, 62, 5}
	col.c.SetBlock(5, 62, 5, 0, ore)
	p.mv.reset(mgl64.Vec3{5.5, 64, 5.5}, 0, 0)
	p.java.out = nil
	p.digShows(protocol.BlockPos{5, 60, 5})
	if blockSent(p, hid) != 0 {
		t.Error("asking for a closed-in block told of an ore")
	}
	p.digShows(protocol.BlockPos{5, 63, 5})
	if uint32(blockSent(p, hid)) != java[ore] {
		t.Error("the ore behind the block being dug is not shown")
	}
	// A column arrives whose edge is open to the ore at the border.
	p.java.out = nil
	next, _ := blockPlayer(t, map[[3]int]string{{0, 50, 0}: "stone"})
	p.putColumn(ChunkPos{1, 0}, next.world.cols[ChunkPos{0, 0}].c, nil)
	if uint32(blockSent(p, edge)) != java[ore] {
		t.Error("the ore at the border is not shown after the next column came")
	}
	// Switched off: everything is told.
	w.hides = false
	if told(hid) != ore {
		t.Error("switched off and still hidden")
	}
}

func BenchmarkColumn(b *testing.B) {
	for _, hides := range []bool{false, true} {
		b.Run(fmt.Sprintf("hides=%v", hides), func(b *testing.B) {
			m := map[[3]int]string{}
			box(m, "stone", 0, -60, 0, 15, 63, 15)
			r := rand.New(rand.NewPCG(3, 4))
			for range 700 { // about what a column has
				m[[3]int{r.IntN(16), r.IntN(120) - 60, r.IntN(16)}] = "iron_ore"
			}
			p, _ := blockPlayer(&testing.T{}, m)
			p.world.hides = hides
			col := p.world.cols[ChunkPos{0, 0}]
			for b.Loop() {
				p.java.out = nil
				_ = p.sendColumn(ChunkPos{0, 0}, col)
			}
		})
	}
}
