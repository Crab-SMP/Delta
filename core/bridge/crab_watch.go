package bridge

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// The checks for Java players. What BDS works out itself needs none: its player moves by its own rules whatever the
// client says, so flying and speed only ever pull the client back. Looked at here is what only the bridge can see: the
// client's own ticks, where its eyes were and what it was shown. Finds go to the engine, which has the mode of each
// check, the staff notes and the Discord channel of CrabGuardAC (player/javaFlags.ts).

const (
	checkTimer      = "timer"
	checkReach      = "reach"
	checkAura       = "aura"
	checkBlockReach = "blockReach"
	checkFastBreak  = "fastBreak"
	checkSpeed      = "speed"
	checkFly        = "fly"
	checkImpossible = "impossible"
)

// A find needs this much evidence, which fades by so much a minute.
var checkLimits = map[string][2]float64{
	checkTimer: {5, 5}, checkReach: {4, 2}, checkAura: {4, 2}, checkBlockReach: {4, 2}, checkFastBreak: {3, 2},
	checkSpeed: {3, 2}, checkFly: {3, 2}, checkImpossible: {2, 0.2},
}

const (
	clientTick    = 50 * time.Millisecond
	timerCredit   = 1500 * time.Millisecond // ticks a slow client may make up for
	timerAhead    = 350 * time.Millisecond
	roughGap      = 300 * time.Millisecond // without a tick from the client: its connection or its computer hangs
	roughLast     = 2 * time.Second
	javaReach     = 3.0
	spearReach    = 4.5
	creativeExtra = 2.0
	reachSlack    = 0.5
	reachStop     = 0.5                    // further than that over the limit a hit does not count
	drawnLate     = 200 * time.Millisecond // a Java client draws others up to three ticks late
	trailSpots    = 24
	aimOff        = 50.0 // degrees past the edge of who was hit
	aimTurn       = 40.0 // degrees a tick from which the look at the click is not known
	aimNear       = 1.0

	javaBlockReach = 4.5
	blockSlack     = 1.5
	digsMost       = 25 // blocks begun in a second

	runSlack  = 0.03 // blocks a tick the client may be ahead of its own physics
	runFades  = 0.05
	runMost   = 6.0
	riseFades = 0.02
	riseMost  = 3.0
	runExcuse = 15 // ticks after the server moved the player
)

// trailSpot is a place an entity was shown at, for the hits on it.
type trailSpot struct {
	pos mgl64.Vec3
	at  time.Time
}

type aim struct {
	e          *entity
	yaw, pitch float32
	now        time.Time
}

// watch is what the checks keep of a player (p.mu).
type watch struct {
	level map[string]float64
	at    map[string]time.Time
	told  map[string]time.Time

	due, came time.Time     // the client's next tick by its own count; when the last one came
	rough     time.Time     // the last time the client hung
	hung      time.Duration // and for how long
	aims      []aim
	digs      []time.Time
	fast      float64
	rise      float64
	mostFast  float64
	mostRise  float64
	excused   uint64
	clock     func() time.Time // tests
}

func (w *watch) now() time.Time {
	if w.clock != nil {
		return w.clock()
	}
	return time.Now()
}

func (p *Player) watched() bool {
	return settingOn(modGuard) && p.rem != nil && !p.inWaiting && p.self.mode != GameCreative && p.self.mode != GameSpectator && !p.self.dead
}

func stops() bool { return setting(modGuardDoes) == guardStops }

// guardFlag is a find on its way to the engine.
type guardFlag struct {
	Player string `json:"player"`
	Check  string `json:"check"`
	Detail string `json:"detail"`
	Ping   int64  `json:"ping"`
	Acts   bool   `json:"acts"`
}

const keptFlags = 30

// NewFlags are the finds of the checks since the last call.
func NewFlags() []guardFlag {
	g := &javaGuard
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.flags
	g.flags = nil
	return append([]guardFlag{}, out...)
}

// evidence adds to a check and tells the staff once there is enough. p.mu is held.
func (p *Player) evidence(check string, weight float64, acts bool, format string, a ...any) {
	w := &p.watch
	if w.level == nil {
		w.level, w.at, w.told = map[string]float64{}, map[string]time.Time{}, map[string]time.Time{}
	}
	now, limit := w.now(), checkLimits[check]
	level := w.level[check]
	if t, ok := w.at[check]; ok {
		level = max(0, level-limit[1]*now.Sub(t).Minutes())
	}
	level += weight
	w.at[check] = now
	if level < limit[0] {
		w.level[check] = level
		return
	}
	if t, ok := w.told[check]; ok && now.Sub(t) < 30*time.Second {
		w.level[check] = limit[0]
		return
	}
	w.level[check], w.told[check] = limit[0]/2, now
	ms, _ := p.javaPing.ms()
	name := p.name
	if p.rem != nil && p.rem.conn != nil {
		name = p.rem.conn.IdentityData().DisplayName
	}
	f := guardFlag{Player: name, Check: check, Detail: fmt.Sprintf(format, a...), Ping: ms, Acts: acts && stops()}
	p.log.Warn("anti-cheat", "check", check, "detail", f.Detail, "ping", ms, "stopped", f.Acts)
	g := &javaGuard
	g.mu.Lock()
	if len(g.flags) < keptFlags {
		g.flags = append(g.flags, f)
	}
	g.mu.Unlock()
}

// ticks counts a tick of the client's against the clock and reports whether the game runs ahead of it: a changed game
// speed. A client that hung makes up for the whole gap at once, which is no cheat.
func (w *watch) ticks(now time.Time) (ahead time.Duration) {
	if w.came.IsZero() {
		w.due, w.came = now, now
		return 0
	}
	if gap := now.Sub(w.came); gap > roughGap {
		w.rough, w.hung = now, gap
	}
	credit := timerCredit
	if now.Sub(w.rough) < roughLast {
		credit += w.hung
	}
	if floor := w.came.Add(-credit); w.due.Before(floor) {
		w.due = floor
	}
	w.came = now
	w.due = w.due.Add(clientTick * 49 / 50) // no two clocks run alike
	return w.due.Sub(now)
}

// runsAhead reports whether this tick of the client's is one too many that is not to reach the server.
func (p *Player) runsAhead() bool {
	w := &p.watch
	now := w.now()
	if w.ticks(now) <= timerAhead || !p.watched() {
		return false
	}
	p.evidence(checkTimer, 1, true, "The game runs faster than it can: more than 20 ticks a second, %d ms ahead of the clock", w.due.Sub(now).Milliseconds())
	w.due = now.Add(timerAhead - clientTick)
	if !stops() {
		w.due = now.Add(timerAhead / 2)
	}
	return stops()
}

// leaveTrail notes where an entity was shown.
func (e *entity) leaveTrail(now time.Time) {
	if e.t.kind&entPlayer == 0 {
		return
	}
	if len(e.trail) == trailSpots {
		copy(e.trail, e.trail[1:])
		e.trail = e.trail[:trailSpots-1]
	}
	e.trail = append(e.trail, trailSpot{e.pos, now})
}

// eachSpot calls f with the places the client may have seen an entity at when it did what has just come in.
func (p *Player) eachSpot(e *entity, now time.Time, f func(at mgl64.Vec3)) {
	ms, ok := p.javaPing.ms()
	if !ok {
		ms = 300
	}
	from := now.Add(-time.Duration(ms)*time.Millisecond*3/2 - drawnLate - 2*clientTick)
	f(e.pos)
	for i := len(e.trail) - 1; i >= 0; i-- {
		f(e.trail[i].pos)
		if i > 0 {
			f(e.trail[i].pos.Add(e.trail[i-1].pos).Mul(0.5))
		}
		if e.trail[i].at.Before(from) {
			return
		}
	}
}

// toBox is the way from a point to the nearest one of a player's box at feet.
func toBox(eye, feet mgl64.Vec3, scale float64) mgl64.Vec3 {
	half, high := 0.3*scale, 1.8*scale
	lo, hi := mgl64.Vec3{feet[0] - half, feet[1], feet[2] - half}, mgl64.Vec3{feet[0] + half, feet[1] + high, feet[2] + half}
	var d mgl64.Vec3
	for i := range d {
		d[i] = max(lo[i], min(hi[i], eye[i])) - eye[i]
	}
	return d
}

// eyes are the places the client's eyes may be at: standing, sneaking, and lying while it swims or glides.
func (p *Player) eyes() []mgl64.Vec3 {
	m := &p.mv
	highs := []float64{eyeHeight, 1.27}
	if m.gliding || m.sim.srv.Swimming || m.sim.srv.InWater {
		highs = append(highs, 0.4)
	}
	var out []mgl64.Vec3
	for _, at := range []mgl64.Vec3{m.raw, m.pos} {
		for _, h := range highs {
			out = append(out, at.Add(mgl64.Vec3{0, h, 0}))
		}
	}
	return out
}

func (p *Player) hitReach() float64 {
	if strings.HasSuffix(p.itemName(p.HeldItem().Stack.NetworkID), "_spear") {
		return spearReach
	}
	return javaReach
}

// watchHit looks at a hit on another player; false: it does not count.
func (p *Player) watchHit(e *entity) bool {
	w, now := &p.watch, p.watch.now()
	if e.t.kind&entPlayer == 0 || !p.watched() || e.vehicle != 0 || p.ents.ride.uniq != 0 || p.mv.away() || now.Sub(w.rough) < roughLast {
		return true
	}
	w.aims = append(w.aims, aim{e, p.mv.yaw, p.mv.pitch, now})
	far, scale := math.Inf(1), max(1, e.javaScale())
	eyes := p.eyes()
	p.eachSpot(e, now, func(at mgl64.Vec3) {
		for _, eye := range eyes {
			far = min(far, toBox(eye, at, scale).Len())
		}
	})
	most := p.hitReach() + reachSlack
	if far <= most {
		return true
	}
	stop := far > most+reachStop
	p.evidence(checkReach, min(1.5, far-most+0.5), stop, "Hit from %.2f blocks where %.1f is the most allowed", far, most)
	return !stop || !stops()
}

func turned(a, b float32) float64 {
	return math.Abs(math.Remainder(float64(a-b), 360))
}

// watchAims looks at the last tick's hits once the client has said where it looks now. p.mu is held.
func (p *Player) watchAims() {
	w := &p.watch
	if len(w.aims) == 0 {
		return
	}
	defer func() { w.aims = w.aims[:0] }()
	hit := map[uint64]bool{}
	for _, a := range w.aims {
		hit[a.e.rid] = true
	}
	if len(hit) > 1 {
		p.evidence(checkAura, 2, false, "Hit %d different players in the same moment", len(hit))
	}
	a := w.aims[len(w.aims)-1]
	if turned(a.yaw, p.mv.yaw) > aimTurn || turned(a.pitch, p.mv.pitch) > aimTurn {
		return
	}
	off, near, scale := 180.0, false, max(1, a.e.javaScale())
	eyes := p.eyes()
	looks := []mgl64.Vec3{lookVec(a.yaw, a.pitch), lookVec(p.mv.yaw, p.mv.pitch)}
	p.eachSpot(a.e, a.now, func(at mgl64.Vec3) {
		for _, eye := range eyes {
			for _, look := range looks {
				// The point of the box nearest to the look, near enough: the one nearest to where the look is at that range.
				d := toBox(eye, at, scale)
				if near = near || d.Len() < aimNear; near {
					return
				}
				d = d.Add(toBox(eye.Add(d), at, scale))
				r := at.Add(mgl64.Vec3{0, 0.9 * scale, 0}).Sub(eye).Len()
				to := toBox(eye.Add(look.Mul(r)), at, scale).Add(look.Mul(r))
				for _, v := range []mgl64.Vec3{d, to} {
					off = min(off, math.Acos(max(-1, min(1, v.Normalize().Dot(look))))*180/math.Pi)
				}
			}
		}
	})
	if !near && off > aimOff {
		p.evidence(checkAura, 1, false, "Hit a player %.0f degrees away from where they were looking", off)
	}
}

// blockAway is how far the client's eyes are from a block.
func (p *Player) blockAway(pos cube.Pos) float64 {
	far := math.Inf(1)
	for _, eye := range p.eyes() {
		var d mgl64.Vec3
		for i := range d {
			d[i] = max(float64(pos[i]), min(float64(pos[i]+1), eye[i])) - eye[i]
		}
		far = min(far, d.Len())
	}
	return far
}

// watchBlock looks at a click on a block; false: it does not count.
func (p *Player) watchBlock(at protocol.BlockPos, dig bool) bool {
	w, now := &p.watch, p.watch.now()
	if !p.watched() || p.mv.away() || p.ents.ride.uniq != 0 || now.Sub(w.rough) < roughLast {
		return true
	}
	if dig {
		w.digs = append(w.digs, now)
		for len(w.digs) > 0 && now.Sub(w.digs[0]) > time.Second {
			w.digs = w.digs[1:]
		}
		if len(w.digs) > digsMost {
			n := len(w.digs)
			w.digs = w.digs[:0]
			p.evidence(checkFastBreak, 1.5, false, "Started on %d blocks within a second", n)
		}
	}
	far := p.blockAway(cube.Pos{int(at[0]), int(at[1]), int(at[2])})
	if far <= javaBlockReach+blockSlack {
		return true
	}
	did := "Used"
	if dig {
		did = "Dug"
	}
	p.evidence(checkBlockReach, 1, true, "%s a block %.1f blocks away where %.1f is the most allowed", did, far, javaBlockReach+blockSlack)
	return !stops()
}

// watchRun holds what the client says of its own movement against a run of the same keys by Java's rules. Once in a
// while they differ, for good they only do when the client does not play by them. p.mu is held.
func (p *Player) watchRun(from, ran, said mgl64.Vec3) {
	m, w := &p.mv, &p.watch
	w.fast, w.rise = max(0, w.fast-runFades), max(0, w.rise-riseFades)
	if !p.watched() || m.fresh || len(m.pending) > 0 || m.held != nil || m.sim.follow || m.sim.borne || p.self.canFly() || p.self.flying || m.gliding || m.glideStart ||
		p.self.sleeping || p.ents.ride.uniq != 0 || p.watches != 0 || p.inLiquid(said) || p.inLiquid(from) || p.movesLocked() || len(m.solids.java) > 0 {
		return
	}
	if m.tick < w.excused || w.now().Sub(w.rough) < roughLast {
		return
	}
	side := math.Hypot(said[0]-from[0], said[2]-from[2]) - math.Hypot(ran[0]-from[0], ran[2]-from[2]) - runSlack
	if side > 0 {
		w.fast += side
	}
	if up := said[1] - ran[1] - runSlack; up > 0 && !m.onGround && !m.wasOnGround {
		w.rise += up
	}
	w.mostFast, w.mostRise = max(w.mostFast, w.fast), max(w.mostRise, w.rise)
	if w.fast > runMost {
		w.fast = 0
		p.evidence(checkSpeed, 1, true, "Got %.0f blocks further than their own keys and speed allow", runMost)
	}
	if w.rise > riseMost {
		w.rise = 0
		p.evidence(checkFly, 1, true, "Stayed up in the air %.0f blocks higher than a fall allows", riseMost)
	}
}

// excuse keeps watchRun quiet for a moment: the server moved the player.
func (p *Player) excuse() { p.watch.excused = p.mv.tick + uint64(p.mv.lagTicks()) + runExcuse }
