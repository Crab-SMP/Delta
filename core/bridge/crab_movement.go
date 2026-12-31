package bridge

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"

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

	relaxedLook    = 20   // ticks on that are looked at
	relaxedPart    = 0.7  // blocks apart sideways that the client is moved for at once
	relaxedAir     = 1.6  // the same upwards while one of them is in the air
	relaxedStay    = 0.12 // apart that is not left for good
	relaxedWrong   = 12   // ticks it may look like more than that (a third of them for a height)
	relaxedPersist = 40   // ticks it may take to steer it away
)

func relaxed() bool { return option("movement", "") == "relaxed" }

type moveEase struct {
	keys  mgl32.Vec2 // the move input of the keys alone
	owed  int        // ticks left to make a missed jump
	apart int        // ticks in a row the two are apart by more than relaxedStay
	bent  bool       // the last hit's arc got another speed already
	wrong int        // ticks in a row they would end up apart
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
		p.ents.ride.uniq != 0 || w.at(vec3d(m.sim.srv.Pos)).Liquid != bdsphys.LiquidNone {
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
	case m.sprinting:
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
	for ; ticks < relaxedLook && !(end.srv.OnGround && end.cli.OnGround); ticks++ {
		p.runBoth(&end, w, &bat, &jat, ji)
	}
	return b, end, ticks + m.lagTicks()
}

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
		e.apart, e.wrong = 0, 0
		return
	}
	b, end, _ := p.ends(w)
	if w.unknown {
		return
	}
	d := apart(&end, ji.Shift)
	if s.arc > 0 && !e.bent && math.Hypot(d[0], d[2]) > arcApart && p.bend(b, d, w, &bat, &jat, ji) {
		e.apart, e.wrong, e.bent = 0, 0, true
		return // the arc of a hit gets another speed: that does not show as a step
	}
	off, high := math.Hypot(d[0], d[2]), math.Abs(d[1])
	down := end.srv.OnGround && end.cli.OnGround
	if off > relaxedStay {
		e.apart++
	} else {
		e.apart = 0
	}
	switch {
	case down && high > taller || !down && high > relaxedAir:
		e.wrong += 3
	case off > relaxedPart:
		e.wrong++
	default:
		e.wrong = 0
	}
	if e.wrong < relaxedWrong && e.apart < relaxedPersist {
		return
	}
	e.apart, e.wrong = 0, 0
	m.stats.moved++
	d = apart(&b, ji.Shift)
	if d.Len() > bigCorrection {
		p.placeAt(vec3d(b.srv.Pos), vec3d(b.srv.Vel), m.yaw, m.pitch)
		return
	}
	d = d.Add(mgl64.Vec3(javaphys.Clear(javaphys.Vec3(mgl64.Vec3(b.cli.Pos).Add(d)), &b.cli, &ji, &jat, w)))
	dv := p.aim(b, d, vec3d(b.srv.Vel).Sub(mgl64.Vec3(b.cli.Vel)), w, &bat, &jat, ji)
	s.arc = 0
	p.nudge(d, dv, false)
}

// moveStats counts what happened to a player's movement, for the log: numbers tell a tester's "it sets me back"
// apart from a lagging client.
type moveStats struct {
	inputs, follow, moved, placed, corrected, pushed, jumps, broken, refused int
	worst                                                                    float64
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
		p.log.Info("movement", "moved", c.moved, "placed", c.placed, "corrected", c.corrected, "pushed", c.pushed, "late_jumps", c.jumps,
			"unknown_ground", c.follow, "apart", math.Round(c.worst*100)/100, "lag_ticks", m.lagTicks()+1, "broken", c.broken, "refused", c.refused)
	}
	*c = moveStats{}
}
