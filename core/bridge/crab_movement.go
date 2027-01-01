package bridge

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"delta/core/internal/bdsphys"
	"delta/core/internal/javaphys"
)

// Option movement = "relaxed": the server's player follows the client, not the other way round. The inputs
// name the place of the server's own player (moveSim.srv), so the server never corrects, however far off the client
// is; the only question is who gives way. Here the move input is steered so that the server's player closes
// the gap (a Java attacker brakes and drops the sprint, a Bedrock one does not), a jump it could not make
// yet is made as soon as it stands, and the client is only moved when the two would end up apart for good.

const (
	steerFrom    = 0.004 // blocks apart that are steered against
	steerForward = 0.708 // the least forward input that keeps the server's sprint (BDS: 0.7071)
	steerBrake   = 0.1   // blocks apart the server's sprint is ended for, when it runs ahead
	steerIdle    = 0.7   // the most without the forward key: more could start a sprint
	owedTicks    = 7     // how long a jump the server's player missed is made up for

	relaxedLook    = 20   // ticks on that are looked at in a liquid
	relaxedPart    = 0.7  // blocks apart sideways that the client is moved for at once
	launchFrom     = 0.9  // the speed a push is a launch from; a hit is under it
	launchLook     = 110  // the ticks looked at after a push: a double jump off the spawn island is long in the air
	launchLast     = 100  // ticks a push counts as the reason for what is apart
	launchPart     = 1.6  // relaxedPart after one: landed, the steering has it back in a second or two
	relaxedAir     = 1.6  // the same upwards while one of them is in the air
	relaxedStay    = 0.12 // apart that is not left for good
	relaxedWrong   = 12   // ticks it may look like more than that (a third of them for a height)
	relaxedPersist = 40   // ticks it may take to steer it away

	// Before the client is moved it is given another speed, which the eye follows: a step is the last thing tried.
	glideAfter   = 3    // ticks it has to look wrong for that
	glidePersist = 12   // and ticks apart by more than relaxedStay
	glideMost    = 0.45 // blocks a tick at most
	glideRest    = 10   // ticks from one to the next
	glideTries   = 3    // in a row, then it is moved
	glideTicks   = 30   // looked at when the landing is further off
	glideLeaves  = 0.5  // the part of what they are apart that may be left
	bendRest     = 2    // ticks between two tries to bend the arc of a hit: the dearest thing done here
	heightSoon   = 3    // ticks before a landing on two heights that it counts
)

func relaxed() bool { return option("movement", "") == "relaxed" }

type moveEase struct {
	keys  mgl32.Vec2 // the move input of the keys alone
	owed  int        // ticks left to make a missed jump
	apart int        // ticks in a row the two are apart by more than relaxedStay
	bent  bool       // the last hit's arc got another speed already
	sinks int        // corrections in a row that would move a client down, where the ground is not known
	// The last push of the server's: our tick then, the one it named, the speed; and how many were written down.
	pushed, pushTold uint64
	push             mgl64.Vec3
	noted            int
	launch           uint64 // our tick at the last push (launched)
	climbing         bool   // the server\'s player is helped out of a liquid
	climbed          int    // for how many ticks
	wrong            int    // ticks in a row they would end up apart
	glides           int    // speeds given in a row
	glided           uint64 // our tick at the last one
	bendNext         uint64 // our tick before which bend is not tried again
}

// jumpsLate reports whether this input is to make the jump the server's player missed.
func (p *Player) jumpsLate(w *moveWorld) bool {
	m := &p.mv
	e := &m.ease
	if e.owed == 0 {
		return false
	}
	if e.owed--; m.onGround || m.sim.follow || p.self.flying || m.gliding || w == nil {
		e.owed = 0
		return false
	}
	if !m.sim.srv.OnGround || m.pos[1] < float64(m.sim.srv.Pos[1])+0.05 {
		return false
	}
	e.owed = 0
	return true
}

// missedJump notes a jump told in this input that the server's player did not make.
func (p *Player) missedJump(jumped bool) {
	m := &p.mv
	if jumped && !m.sim.follow && !p.self.flying && m.sim.srv.Vel[1] <= 0 && !m.sim.srv.OnGround {
		m.ease.owed = owedTicks
		m.stats.jumps++
	}
}

// steer turns the move input so that the server's player comes to where the client is.
func (p *Player) steer(mv mgl32.Vec2, in bdsphys.Input, w *moveWorld) mgl32.Vec2 {
	m := &p.mv
	if w == nil || m.sim.follow || !m.sim.known || m.held != nil || m.away() || p.self.flying || m.gliding || p.self.sleeping || p.self.dead ||
		p.ents.ride.uniq != 0 {
		return mv
	}
	at := p.bdsAttributes()
	in.Motion, in.Teleport, in.Riptide = m.sim.motion, m.sim.teleport, 0
	in.Solids, in.NearSolid = m.solids.bds, m.solids.near
	if m.use.srv {
		in.UseModifier = bdsphys.UseDefault
	}
	run := func(v mgl32.Vec2) bdsphys.State {
		in.Move = [2]float32{v[0], v[1]}
		return bdsphys.Step(m.sim.srv, &in, &at, w)
	}
	plain := run(mv)
	lacks := func(s *bdsphys.State) mgl64.Vec3 {
		d := m.pos.Sub(vec3d(s.Pos))
		return mgl64.Vec3{d[0], 0, d[2]}
	}
	gap, ticks := lacks(&plain), 0.0
	if m.sim.arc > 0 || len(m.pending) > 0 {
		// A hit reaches the client later: only where the two come down counts.
		w.unknown = false
		_, end, n := p.ends(w)
		if w.unknown {
			return mv
		}
		d := apart(&end, false)
		gap, ticks = mgl64.Vec3{-d[0], 0, -d[2]}, float64(n)
	}
	if gap.Len() < steerFrom {
		return mv
	}
	// What one unit of input does, measured: ground, ice, speed effects and the air all differ.
	probe := mv.Mul(0.5)
	if mv.Len() < 0.2 {
		probe = mgl32.Vec2{0, 0.4}
	}
	other := run(probe)
	power := vec3d(plain.Pos).Sub(vec3d(other.Pos)).Len() / float64(mv.Sub(probe).Len())
	if power < 1e-3 {
		return mv
	}
	// The speed the gap closes with by itself counts too, else it swings past.
	fast := mgl64.Vec3{m.sim.cli.Vel[0] - float64(plain.Vel[0]), 0, m.sim.cli.Vel[2] - float64(plain.Vel[2])}
	want := gap.Add(fast.Mul(1.5)).Mul(0.8 / power)
	if ticks > 0 {
		want = gap.Mul(1.5 / (power * ticks))
	}
	sin, cos := math.Sincos(float64(m.yaw) * math.Pi / 180)
	add := mgl32.Vec2{float32(want[0]*cos + want[2]*sin), float32(-want[0]*sin + want[2]*cos)}
	out := mv.Add(add)
	if out.Len() > 1 {
		out = out.Mul(1 / out.Len())
	}
	switch {
	case m.sprinting && !m.ease.climbing:
		if out[1] > 0.2 || gap.Len() < steerBrake {
			out[1] = max(out[1], steerForward)
		}
		side := float32(math.Sqrt(float64(max(0, 1-out[1]*out[1]))))
		out[0] = max(-side, min(side, out[0]))
	case out[1] > steerIdle && mv[1] < steerForward:
		out[1] = steerIdle
	}
	return out
}

// ends runs both on: to when something sent now reaches the client, and to when both stand (in between one is only
// some ticks ahead in the same arc), with the ticks to there.
func (p *Player) ends(w *moveWorld) (b, end both, ticks int) {
	m := &p.mv
	bat, jat, ji := p.bdsAttributes(), p.javaAttributes(), p.javaInput()
	b = both{srv: m.sim.srv, cli: m.sim.cli}
	for range m.lagTicks() {
		p.runBoth(&b, w, &bat, &jat, ji)
	}
	b.n = min(b.n, len(m.pending))
	for ; b.n < len(m.pending); b.n++ {
		m.pending[b.n].give(&b.cli)
	}
	end = b
	ji.Jump = false
	look := launchLook
	if end.srv.InWater || end.srv.InLava { // nobody lands there
		look = relaxedLook
	}
	for ; ticks < look && !(end.srv.OnGround && end.cli.OnGround); ticks++ {
		p.runBoth(&end, w, &bat, &jat, ji)
	}
	return b, end, ticks + m.lagTicks()
}

// launched reports whether the player flies, or has just landed, from a push of the server's. The client got that some
// ticks later and is that far behind in the same arc: blocks in a fast fall, and nothing at all once both are down. Put
// where the server's player was, it stood still in the air for a moment.
func (m *movement) launched() bool { return m.ease.launch != 0 && m.tick-m.ease.launch < launchLast }

// easeClient is settle for a server that follows: it moves the client only when steering cannot bring the two together.
func (p *Player) easeClient(w *moveWorld) {
	m := &p.mv
	s := &m.sim
	e := &m.ease
	bat, jat, ji := p.bdsAttributes(), p.javaAttributes(), p.javaInput()
	w.unknown = false
	p.keepPace(w, ji)
	now := m.pos.Sub(vec3d(s.srv.Pos))
	side := math.Hypot(now[0], now[2])
	if side < relaxedStay && math.Abs(now[1]) < taller && len(m.pending) == 0 {
		e.apart, e.wrong, e.glides = 0, 0, 0
		return
	}
	b, end, ticks := p.ends(w)
	if w.unknown {
		return
	}
	d := apart(&end, ji.Shift)
	if s.arc > 0 && !e.bent && math.Hypot(d[0], d[2]) > arcApart && m.tick >= e.bendNext {
		if p.bend(b, d, w, &bat, &jat, ji) {
			e.apart, e.wrong, e.bent = 0, 0, true
			return // the arc of a hit gets another speed: that does not show as a step
		}
		e.bendNext = m.tick + bendRest
	}
	off, high := math.Hypot(d[0], d[2]), math.Abs(d[1])
	down, part := end.srv.OnGround && end.cli.OnGround, relaxedPart
	if m.launched() {
		part = launchPart
	}
	afloat := end.srv.InWater || end.srv.InLava || p.inLiquid(mgl64.Vec3(s.cli.Pos))
	if !afloat && !end.srv.OnGround && !end.cli.OnGround || !down && m.launched() {
		// One falls some ticks behind the other, blocks in a fast fall and nothing at all once both are down: no
		// telling yet.
		e.apart, e.wrong = 0, 0
		return
	}
	if off > relaxedStay {
		e.apart++
	} else {
		e.apart = 0
	}
	switch {
	case e.climbing && e.climbed < climbTicks && math.Abs(now[1]) < climbHigh && side < climbHigh:
		// It is on its way out of the water after the client.
	case down && high > taller && off < part && ticks-m.lagTicks() > heightSoon:
		// On a ledge or next to it: the keys decide that until the landing.
	case down && high > taller || !down && high > relaxedAir:
		e.wrong += 3
	case off > part:
		e.wrong++
	default:
		e.wrong = 0
	}
	if !afloat && !e.climbing && (e.wrong >= glideAfter || e.apart >= glidePersist) && e.glides < glideTries {
		if m.tick-e.glided < glideRest {
			return
		}
		if p.glide(b, d, min(ticks, glideTicks), w, &bat, &jat, ji) {
			e.glides, e.glided = e.glides+1, m.tick
			e.apart, e.wrong = 0, 0
			return
		}
	}
	if e.wrong < relaxedWrong && e.apart < relaxedPersist {
		return
	}
	if debugMove {
		p.log.Info("MV step", "tick", m.tick, "wrong", e.wrong, "apart", e.apart, "now", now, "end", d, "down", down, "pushed", m.tick-e.pushed)
	}
	e.apart, e.wrong = 0, 0
	m.stats.moved++
	s.arc = 0
	d = apart(&b, ji.Shift)
	m.stats.step = max(m.stats.step, d.Len())
	// A step counted from where the client is lands wherever it is by then. Down it may land in the floor, and a Java
	// player inside of a block falls through it: so a step is only ever sideways, and into free space.
	step := mgl64.Vec3{d[0], 0, d[2]}
	if height := down && high > taller || !down && high > relaxedAir; height || step.Len() > bigCorrection || !p.roomAt(mgl64.Vec3(b.cli.Pos).Add(step), w) {
		p.placeSafe(w)
		return
	}
	dv := p.aim(b, step, vec3d(b.srv.Vel).Sub(mgl64.Vec3(b.cli.Vel)), w, &bat, &jat, ji)
	dv[1] = 0
	p.nudge(step, dv, false)
}

// glide gives the client a speed sideways that takes it to where the server's player will be. Nothing of it is a step:
// it is drawn like any other movement, and walls hold it.
func (p *Player) glide(b both, off mgl64.Vec3, ticks int, w *moveWorld, bat *bdsphys.Attributes, jat *javaphys.Attributes, ji javaphys.Input) bool {
	ticks = max(ticks, 8)
	lands := func(dv mgl64.Vec3) mgl64.Vec3 {
		o := b
		o.cli.Vel = javaphys.Vec3(mgl64.Vec3(o.cli.Vel).Add(dv))
		for i := 0; i < ticks; i++ {
			p.runBoth(&o, w, bat, jat, ji)
		}
		return apart(&o, ji.Shift)
	}
	was := lands(mgl64.Vec3{})
	var dv mgl64.Vec3
	for _, i := range [2]int{0, 2} {
		if math.Abs(was[i]) < relaxedStay/2 {
			continue
		}
		lo, hi := 0.0, math.Copysign(glideMost, was[i])
		for range 6 {
			dv[i] = (lo + hi) / 2
			if lands(dv)[i]*was[i] > 0 {
				lo = dv[i]
			} else {
				hi = dv[i]
			}
		}
	}
	if dv.Len() < 1e-3 {
		return false
	}
	left := lands(dv)
	if math.Hypot(left[0], left[2]) > max(relaxedStay, glideLeaves*math.Hypot(was[0], was[2])) || math.Abs(off[1]) > taller && math.Abs(left[1]) > taller {
		return false
	}
	p.mv.stats.glides++
	p.mv.stats.ease = max(p.mv.stats.ease, dv.Len())
	p.nudge(mgl64.Vec3{}, dv, false)
	return true
}

// moveStats counts what happened to a player's movement, for the log: numbers tell a tester's "it sets me back"
// apart from a lagging client.
type moveStats struct {
	inputs, follow, moved, placed, corrected, pushed, jumps, broken, refused, glides int
	worst, step, ease                                                                float64
}

const statsEvery = 600 // inputs

// countMove adds an input and says every half minute what went on, when anything did.
func (p *Player) countMove() {
	m := &p.mv
	c := &m.stats
	c.inputs++
	if m.sim.follow {
		c.follow++
	} else if !m.away() {
		c.worst = max(c.worst, m.pos.Sub(vec3d(m.sim.srv.Pos)).Len())
	}
	if c.inputs < statsEvery {
		return
	}
	if c.moved+c.placed+c.corrected+c.refused+c.jumps > 0 || c.follow > statsEvery/10 {
		p.log.Info("movement", "moved", c.moved, "placed", c.placed, "eased", c.glides, "corrected", c.corrected, "pushed", c.pushed, "late_jumps", c.jumps,
			"unknown_ground", c.follow, "apart", math.Round(c.worst*100)/100, "step", math.Round(c.step*100)/100, "ease", math.Round(c.ease*100)/100, "lag_ticks", m.lagTicks()+1, "broken", c.broken, "refused", c.refused,
			"ran_ahead", math.Round(p.watch.mostFast*100)/100, "stayed_up", math.Round(p.watch.mostRise*100)/100)
	}
	*c = moveStats{}
	p.watch.mostFast, p.watch.mostRise = 0, 0
}

// roomAt reports whether a standing client at a place is in no block, a hair of leeway aside.
func (p *Player) roomAt(pos mgl64.Vec3, w *moveWorld) bool {
	const hair = 1e-3
	for x := mfloor(pos[0] - 0.3 + hair); x <= mfloor(pos[0]+0.3-hair); x++ {
		for z := mfloor(pos[2] - 0.3 + hair); z <= mfloor(pos[2]+0.3-hair); z++ {
			for y := mfloor(pos[1]) - 1; y <= mfloor(pos[1]+1.8-hair); y++ {
				for _, b := range w.JavaBlock(int(x), int(y), int(z)).Shape {
					if pos[0]+0.3-hair > x+b[0] && pos[0]-0.3+hair < x+b[3] && pos[1]+1.8-hair > y+b[1] && pos[1]+hair < y+b[4] &&
						pos[2]+0.3-hair > z+b[2] && pos[2]-0.3+hair < z+b[5] {
						return false
					}
				}
			}
		}
	}
	return true
}

// placeSafe puts the client where the server's player is, out of any block that is a little higher on Java.
func (p *Player) placeSafe(w *moveWorld) {
	m := &p.mv
	at, vel := p.placed()
	for range 8 {
		if p.roomAt(at, w) {
			break
		}
		at[1] += 0.125
	}
	p.placeAt(at, vel, m.yaw, m.pitch)
}

const (
	sinksMost  = 3  // corrections downwards in a row that are believed
	pushedLast = 25 // ticks a correction is put down to the push before it
	notedMost  = 12 // lines a session
)

// sinks takes the way down out of a correction near blocks whose shape is not known: counted from where the client is
// by then it would end in the floor. When the server keeps saying it the client is put there.
func (p *Player) sinks(srv, vel mgl64.Vec3, off *mgl64.Vec3) {
	m := &p.mv
	off[1] = 0
	if m.ease.sinks++; m.ease.sinks < sinksMost {
		return
	}
	m.ease.sinks = 0
	m.sim.srv.Pos, m.sim.srv.Vel = vec3f(srv), vec3f(vel)
	if w := p.moves(); w != nil {
		for i := 0; i < 8 && !p.roomAt(srv, w); i++ {
			srv[1] += 0.125
		}
	}
	p.placeAt(srv, vel, m.yaw, m.pitch)
}

// noteCorrection writes down how the server's player really moved after a push, next to what was reckoned.
func (p *Player) noteCorrection(t uint64, srv, vel, said mgl64.Vec3) {
	m := &p.mv
	e := &m.ease
	if e.pushed == 0 || m.tick-e.pushed > pushedLast || e.noted >= notedMost {
		return
	}
	e.noted++
	r := func(v mgl64.Vec3) [3]float64 {
		return [3]float64{math.Round(v[0]*1000) / 1000, math.Round(v[1]*1000) / 1000, math.Round(v[2]*1000) / 1000}
	}
	h := &m.history[t%historyLen]
	p.log.Info("push then correction", "push", r(e.push), "push_tick", e.pushTold, "our_tick_then", e.pushed, "tick", t, "off", r(srv.Sub(said)), "speed", r(vel), "reckoned_speed", r(vec3d(h.srv.Vel)))
	e.pushed = 0
}

const (
	climbTicks = 80  // how long the server's player gets to follow the client out of a liquid
	climbHigh  = 3.0 // blocks they may be apart meanwhile
)

// climbsOut reports whether the server's player needs help out of a liquid: a sprinting Bedrock player goes on swimming
// against the bank where a Java player hops out. It hears no sprint then and the jump key, and climbs like one that only
// treads water.
func (p *Player) climbsOut(jumpKey bool) bool {
	m := &p.mv
	e := &m.ease
	above := m.pos[1] - float64(m.sim.srv.Pos[1])
	e.climbing = !m.sim.follow && (above > 0.15 && !p.inLiquid(m.pos) || jumpKey && m.hCollision)
	if e.climbing {
		e.climbed++
	} else {
		e.climbed = 0
	}
	return e.climbing
}

func (p *Player) inLiquid(at mgl64.Vec3) bool {
	w := p.moves()
	return w != nil && w.at(at).Liquid != bdsphys.LiquidNone
}

// climbs reports whether the server's player is on a ladder or the like, where both games move by the tick.
func (p *Player) climbs(w *moveWorld) bool {
	switch w.at(vec3d(p.mv.sim.srv.Pos)).Kind {
	case bdsphys.KindLadder, bdsphys.KindVine, bdsphys.KindScaffolding, bdsphys.KindPowderSnow:
		return true
	}
	return false
}

// jumpButton tells of the jump key itself, apart from what it does: BDS makes the scripts' button events from these
// flags (a double jump listens for a press in the air). They follow the key as the player holds it, not the jumps: told
// only in the ticks of a jump, a held key was a new press with every hop, and a press in the air was none.
// A Bedrock client folds its elytra when jump is pressed again in the air, a Java client glides on: that press is not
// told. The one that opens it is.
func (p *Player) jumpButton(flags *protocol.InputFlags) {
	m := &p.mv
	down := m.keys&keyJump != 0
	switch {
	case down && !m.wasJumpKey && !m.gliding:
		m.jumpTold = true
		flags.Set(packet.InputFlagJumpPressedRaw)
	case !down && m.jumpTold:
		m.jumpTold = false
		flags.Set(packet.InputFlagJumpReleasedRaw)
	}
	if m.jumpTold {
		flags.Set(packet.InputFlagJumpCurrentRaw)
	}
}
