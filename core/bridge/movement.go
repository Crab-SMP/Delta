package bridge

import (
	"math"
	"time"

	"github.com/ezchr/go-mcjava/latest"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"delta/core/internal/bdsphys"
)

// Own movement. The Java client simulates the player itself (with Bedrock's movement attributes,
// self.go) and reports positions; every client tick (client_tick_end) becomes one PlayerAuthInput
// carrying that tick's position, delta, rotation and input flags, so the server sees the same
// tick-by-tick movement a Bedrock client would send. If the client stops ticking (loading screen)
// the bridge keeps inputs going from the tick timer.
//
// Server corrections (CorrectPlayerMovePrediction) name the tick they apply to: the bridge keeps
// the positions it sent per tick, so the correction is the offset between the server's position
// and what was sent then. That offset is applied to the client's current position as a relative
// player_position (look kept, velocity set to the server's: see nudge), and to the
// positions sent since, so a later correction of an already corrected tick does not apply twice.
// Only big corrections (and the server's teleports, MovePlayer) put the client at an absolute
// position.

// bigCorrection is how far off (blocks) a correction must be to teleport instead of nudging.
const bigCorrection = 3.0

// Both games slow a sneaking player's input by sneakInput. An input cut to cutInput ends BDS's sprint.
const (
	sneakInput = 0.3
	cutInput   = 0.70
)

// historyLen is how many sent ticks are remembered for corrections.
const historyLen = 128

// movement is the Java client's movement as the bridge reports it to the server.
type movement struct {
	pos        mgl64.Vec3 // feet position, in the frame the server knows
	yaw, pitch float32
	onGround   bool
	hCollision bool
	keys       byte // Java player_input flags
	sprinting  bool

	tick    uint64
	lastPos mgl64.Vec3 // position of the last input
	history [historyLen]sentTick
	use     itemUse
	gear    moveGear
	solids  solids
	pistons []pistonRun
	srvLag  uint64 // inputs under way to the server and back, by the last it named

	// pending are teleports the client has not accepted yet. Client positions before an
	// absolute one are ignored; before relative ones, their offsets are added.
	pending []pendingTeleport
	// teleported: the next input confirms a server teleport (HandledTeleport).
	teleported bool
	// held is a server teleport waiting for the Java client to have the chunks there.
	held *heldTeleport

	wasOnGround, wasJumpKey, wasSneaking, wasSprinting bool
	jumpTold                                           bool    // the server was told that the jump key is down (jumpButton)
	glideSign                                          float32 // flight glide move input (sendInput)
	flyChange                                          int     // 1 started flying, -1 stopped
	// glideStart: the Java client opened its elytra (player_command start_fall_flying) and the next
	// input tells BDS; gliding: BDS was told it glides. The Java client ends a glide by itself (on
	// the ground, in water, flying) without a packet, so sendInput tells BDS then.
	glideStart, gliding bool
	pace                pace      // of the client on the ground (movement_pace.go)
	flyRequested        time.Time // when the client last asked to fly or to stop (RequestAbility)
	swungAtAir          bool
	lastDig             time.Time // the last input with a block being mined (swingair.go)
	swingDidSomething   bool      // a dig, use or hit since the last input (swingair.go)

	// shiftKey is the shift key of the last input sent: the Java client crouches by the key of
	// the tick before, the sprint ends then (sendInput).
	shiftKey bool
	sim      moveSim // both games' players (movement_sim.go)
	// raw is where the client itself last said it is: without the teleports it has not got yet.
	raw mgl64.Vec3
	// rocket is the last rocket that pushes the gliding player (entities_meta.go).
	rocket uint64
	// boostSaid is the tick the server last told of a rocket's push in, with its length.
	boostSaid uint64
	// boostGuess is the tick up to which a rocket just used is taken to push it without the server's word.
	boostGuess uint64
	// sneakLate: the player began to sneak further out over an edge than BDS can hold it.
	sneakLate bool
	// tpReply: the next Pos+Rot is the client's answer to a relative teleport.
	tpReply bool
	quiet   quietMove
	// fresh: the client has answered a teleport and not moved since. Its tick may end like that.
	fresh bool

	lastInput   time.Time
	corrections int
	ease        moveEase
	stats       moveStats
	// tpLag is how many ticks the client takes to apply a teleport (measured on the timed ones).
	tpLag   float64
	tpTimed bool // one was timed; until then tpLag is a guess from the ping (guessLag)
	// speedSent is the input tick the client was last sent its speed after (sprintToggled).
	speedSent uint64
	// sleepAt is the server's position of the player while asleep (eyes, Bedrock's: sleep.go);
	// waking: out of bed, the server's next position for the player is where it stands up.
	sleepAt mgl64.Vec3
	waking  bool
	// barrierTick is the last tick sent before the last absolute teleport, to barrierPos.
	barrierTick uint64
	barrierPos  mgl64.Vec3
}

type sentTick struct {
	tick   uint64
	pos    mgl64.Vec3    // as told
	in     bdsphys.Input // and the rest of the input
	srv    bdsphys.State // the server's player after it
	follow bool
	waits  bool          // for the blocks there
	moving []bdsphys.Box // of the boxes in it those a piston moves
}

type heldTeleport struct {
	pos        mgl64.Vec3
	yaw, pitch float32
	since      time.Time
}

type pendingTeleport struct {
	id       int32
	absolute bool
	offset   mgl64.Vec3 // absolute: the place itself
	vel      mgl64.Vec3 // what it adds to the speed
	setsVel  bool       // it is the speed
	tick     uint64     // the input it was sent after
}

// Java player_input flags.
const (
	keyForward = 1 << iota
	keyBackward
	keyLeft
	keyRight
	keyJump
	keyShift
	keySprint
)

// reset starts movement afresh at pos (a new connection or dimension).
func (m *movement) reset(pos mgl64.Vec3, yaw, pitch float32) {
	tick := m.tick
	*m = movement{pos: pos, lastPos: pos, yaw: yaw, pitch: pitch, tick: tick, tpLag: max(m.tpLag, 1), tpTimed: m.tpTimed, pace: m.pace}
	m.start(pos)
}

// guessLag takes the client's round trip for the ticks a teleport needs, until one was timed: the first
// one after a join would come as a surprise otherwise. A client that is busy loading answers late.
func (m *movement) guessLag(rtt time.Duration) {
	if !m.tpTimed && rtt < time.Second/2 {
		m.tpLag = 1 + rtt.Seconds()*20
	}
}

// InputHook adds to a PlayerAuthInput before it is sent (block actions, item interactions, item
// stack requests, vehicle input: later milestones). It runs with p.mu held.
type InputHook func(p *Player, pk *packet.PlayerAuthInput, flags *protocol.InputFlags)

var inputHooks []InputHook

// OnInput registers an InputHook. Only call it from init.
func OnInput(h InputHook) { inputHooks = append(inputHooks, h) }

// AfterInput queues a packet to send right after the next PlayerAuthInput.
func (p *Player) AfterInput(pk packet.Packet) { p.afterInput = append(p.afterInput, pk) }

func init() {
	OnJava(latest.ServerboundPlayAcceptTeleportation, func(p *Player, r *wireReader) error {
		id := r.VarInt()
		m := &p.mv
		for len(m.pending) > 0 && m.pending[0].id <= id {
			t := m.pending[0]
			if t.id == id && t.tick != 0 && m.tick >= t.tick {
				// The client applied it before the movement of the tick after this one.
				m.tpLag, m.tpTimed = 0.7*m.tpLag+0.3*float64(m.tick-t.tick+1), true
			}
			m.tpReply = !t.absolute
			t.give(&m.sim.cli)
			m.raw = mgl64.Vec3(m.sim.cli.Pos)
			m.pending = m.pending[1:]
		}
		return r.Err
	})
	OnJava(latest.ServerboundPlayMovePlayerPos, func(p *Player, r *wireReader) error {
		x, y, z := r.Float64(), r.Float64(), r.Float64()
		flags := r.Byte()
		if r.Err == nil {
			p.mv.quiet.moved(mgl64.Vec3{x, y, z}, false)
			p.clientMove(&mgl64.Vec3{x, y, z}, nil, flags)
		}
		return r.Err
	})
	OnJava(latest.ServerboundPlayMovePlayerPosRot, func(p *Player, r *wireReader) error {
		x, y, z := r.Float64(), r.Float64(), r.Float64()
		yaw, pitch := r.Float32(), r.Float32()
		flags := r.Byte()
		reply := p.mv.tpReply
		if reply {
			// The client answers a teleport with "not on the ground, no collision" whatever is
			// the case, and says nothing more while it stands still: after a small shift what
			// it said before still holds.
			p.mv.tpReply = false
			if flags &^= 3; p.mv.onGround {
				flags |= 1
			}
			if p.mv.hCollision {
				flags |= 2
			}
		}
		if r.Err == nil {
			p.mv.quiet.moved(mgl64.Vec3{x, y, z}, reply)
			p.clientMove(&mgl64.Vec3{x, y, z}, &[2]float32{yaw, pitch}, flags)
			if reply {
				p.mv.fresh = true
			}
		}
		return r.Err
	})
	OnJava(latest.ServerboundPlayMovePlayerRot, func(p *Player, r *wireReader) error {
		yaw, pitch := r.Float32(), r.Float32()
		flags := r.Byte()
		if r.Err == nil {
			p.clientMove(nil, &[2]float32{yaw, pitch}, flags)
		}
		return r.Err
	})
	OnJava(latest.ServerboundPlayMovePlayerStatusOnly, func(p *Player, r *wireReader) error {
		flags := r.Byte()
		if r.Err == nil {
			p.clientMove(nil, nil, flags)
		}
		return r.Err
	})
	OnJava(latest.ServerboundPlayPlayerInput, func(p *Player, r *wireReader) error {
		p.mv.keys = r.Byte()
		return r.Err
	})
	OnJava(latest.ServerboundPlayPlayerCommand, func(p *Player, r *wireReader) error {
		r.VarInt() // entity id
		switch r.VarInt() {
		case latest.PlayerCommandStopSleeping: // the bed screen's leave button
			p.leaveBed()
		case latest.PlayerCommandStartSprinting:
			p.mv.sprinting = true
			p.sprintToggled()
		case latest.PlayerCommandStopSprinting:
			p.mv.sprinting = false
			p.sprintToggled()
		case latest.PlayerCommandStartFallFlying: // the client opened its elytra
			p.mv.glideStart = true
		}
		return r.Err
	})
	OnJava(latest.ServerboundPlayClientTickEnd, func(p *Player, r *wireReader) error {
		if p.rem != nil && !p.inWaiting {
			p.watchAims()
			if !p.runsAhead() { // crab_watch.go
				p.sendInput()
				p.rem.flushNow()
			}
		}
		return nil
	})
	OnJava(latest.ServerboundPlayPlayerAbilities, func(p *Player, r *wireReader) error {
		flying := r.Byte()&2 != 0
		s := &p.self
		if !s.canFly() || flying == s.flying {
			return r.Err
		}
		s.flying = flying
		if flying {
			p.mv.flyChange = 1
		} else {
			p.mv.flyChange = -1
		}
		// The next input tells the server (sendInput). Until then its abilities still say the
		// old state.
		p.mv.flyRequested = time.Now()
		return r.Err
	})
	OnJava(latest.ServerboundPlayPunch, func(p *Player, r *wireReader) error {
		if p.rem == nil {
			return nil // no server yet (the waiting area)
		}
		p.mv.swungAtAir = true
		p.Write(&packet.Animate{ActionType: packet.AnimateActionSwingArm, EntityRuntimeID: p.rem.gd.EntityRuntimeID})
		return nil
	})
	OnJava(latest.ServerboundPlayPlayerLoaded, func(p *Player, r *wireReader) error {
		p.javaLoaded = true
		if p.rem != nil {
			p.win.forgotten() // once more, now that the client surely has its new player
			p.rem.finishLoading()
		}
		if p.dimLoaded != nil {
			p.dimLoaded()
			p.dimLoaded = nil
		}
		return nil
	})

	OnBedrock(packet.IDMovePlayer, func(p *Player, pk *packet.MovePlayer) {
		if pk.EntityRuntimeID != p.rem.gd.EntityRuntimeID {
			p.ents.handleMovePlayer(pk) // another player (entities.go)
			return
		}
		pos := vec64(pk.Position).Sub(mgl64.Vec3{0, eyeHeight, 0})
		p.log.Debug("server moved us", "pos", pos, "mode", pk.Mode, "tick", pk.Tick)
		p.syncTick(pk.Tick)
		if pk.Mode == packet.MoveModeRotation {
			p.mv.yaw, p.mv.pitch = pk.Yaw, pk.Pitch
			p.sendPosition(mgl64.Vec3{}, pk.Yaw, pk.Pitch, relX|relY|relZ|relDX|relDY|relDZ)
			return
		}
		if p.self.sleeping && vec64(pk.Position).Sub(p.mv.sleepAt).Len() < 1 {
			// Put into the bed: the Java client lies in it by itself (sleep.go).
			p.mv.sleepAt, p.mv.teleported = vec64(pk.Position), true
			return
		}
		if e := p.mv.history[pk.Tick%historyLen]; pk.Mode != packet.MoveModeTeleport && p.pistonShoved() && pos.Sub(vec3d(e.srv.Pos)).Len() < 3 &&
			p.serverSaid(pk.Tick, pos, vec3d(e.srv.Vel), pk.OnGround) {
			return
		}
		p.self.yaw, p.self.pitch = pk.Yaw, pk.Pitch
		p.teleportFrom(pk.Tick, pos, pk.Yaw, pk.Pitch)
	})
	OnBedrock(packet.IDCorrectPlayerMovePrediction, (*Player).correction)
	OnBedrock(packet.IDMovementEffect, func(p *Player, pk *packet.MovementEffect) {
		if pk.EntityRuntimeID == p.rem.gd.EntityRuntimeID && pk.Type == packet.MovementEffectTypeGlideBoost {
			if debugMove {
				p.log.Info("MV boost", "ticks", pk.Duration, "tick", pk.Tick, "ourTick", p.mv.tick)
			}
			p.serverBoosts(int(pk.Duration), pk.Tick)
		}
	})
	OnBedrockStop(packet.IDSetActorMotion, func(p *Player, pk *packet.SetActorMotion) bool {
		if pk.EntityRuntimeID != p.rem.gd.EntityRuntimeID {
			return false // another entity (entities, milestone 2)
		}
		// Knockback, explosions, launch pads: the client moves itself with the server's velocity.
		if debugMove {
			p.log.Info("MV motion", "vel", pk.Velocity, "tick", pk.Tick, "ourTick", p.mv.tick)
		}
		p.serverPushed(vec64(pk.Velocity), pk.Tick)
		return true
	})
}

// clientMove applies a movement packet of the Java client.
func (p *Player) clientMove(pos *mgl64.Vec3, rot *[2]float32, flags byte) {
	m := &p.mv
	// Until it is where the server put it, it looks where it did before: after a change of worlds at -180, wherever
	// the player looked.
	if rot != nil && !m.away() && valid(float64(rot[0])) && valid(float64(rot[1])) {
		m.yaw, m.pitch = rot[0], max(-90, min(90, rot[1]))
		if math.Abs(float64(rot[1])) > 90.01 && p.watched() {
			p.evidence(checkImpossible, 1.1, false, "Looked %.0f degrees up or down, past where a head can turn", math.Abs(float64(rot[1])))
		}
	}
	if m.held != nil {
		return // the client is not at the server's position yet (teleportTo)
	}
	m.onGround, m.hCollision, m.fresh = flags&1 != 0, flags&2 != 0, false
	if pos == nil || !valid(pos[0]) || !valid(pos[1]) || !valid(pos[2]) {
		return
	}
	m.raw = *pos
	var off mgl64.Vec3
	for _, t := range m.pending {
		if t.absolute {
			return // the client has not got to the server's position yet
		}
		off = off.Add(t.offset)
	}
	m.pos = pos.Add(off)
	if p.inWaiting {
		return
	}
	p.self.pos = m.pos
	p.sendCentre(m.pos, false)
}

func valid(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && math.Abs(v) < 3e7 }

func mfloor(v float64) float64 { return math.Floor(v) }

// teleportTo puts the client at an absolute position for a server teleport: the next input says
// it was handled.
//
// A teleport to where the Java client has no chunks yet (an island, a portal to another area)
// waits for them: the Java client simulates a player in a column it does not have as falling
// through air, and BDS (which stands the player on the ground) corrected it for a second or
// more after every such teleport. Until the columns are shown, the client stays where it was
// (its positions are not used), its chunk centre moves to the target so the chunks come, and
// the server gets standing-still inputs at the target.
func (p *Player) teleportTo(pos mgl64.Vec3, yaw, pitch float32) { p.teleportFrom(0, pos, yaw, pitch) }

// teleportFrom is teleportTo for a teleport the server made after input t (0: not known).
func (p *Player) teleportFrom(t uint64, pos mgl64.Vec3, yaw, pitch float32) {
	m := &p.mv
	m.teleported, m.waking = true, false
	if m.sim.since = t; t == 0 || t > m.tick {
		m.sim.since = m.tick
	}
	if at := vec3f(pos); t == 0 || !p.serverDid(t, nil, &at) {
		m.sim.since = 0
		m.sim.srv = bdsphys.Respawned(m.sim.srv, at)
		m.sim.motion, m.sim.teleport = nil, nil
	}
	if p.world != nil && !p.shown(pos) {
		m.held = &heldTeleport{pos: pos, yaw: yaw, pitch: pitch, since: time.Now()}
		m.barrierTick, m.barrierPos = m.tick, pos
		m.pos, m.lastPos = pos, pos
		m.yaw, m.pitch = yaw, pitch
		p.self.pos = pos
		p.sendCentre(pos, false)
		return
	}
	m.held = nil
	m.yaw, m.pitch = yaw, pitch
	at, vel := p.placed()
	p.placeAt(at, vel, yaw, pitch)
}

// serverPushed takes in a velocity the server gave the player after input t (knockback, explosions, launch
// pads). The client flies the same arc as the server's player, some ticks later: moveSim.arc.
func (p *Player) serverPushed(vel mgl64.Vec3, t uint64) {
	m := &p.mv
	v := vec3f(vel)
	p.serverDid(t, &v, nil)
	m.stats.pushed++
	p.excuse()
	m.ease.pushed, m.ease.pushTold, m.ease.push = m.tick, t, vel
	if m.ease.launch = 0; vel.Len() > launchFrom {
		m.ease.launch = m.tick
	}
	m.ease.bent = false
	p.nudge(mgl64.Vec3{}, vel, true)
	m.sim.arc = arcTicks + m.lagTicks()
	p.settle()
}

// heldTimeout is how long a teleport waits for its chunks at most.
const heldTimeout = 3 * time.Second

// releaseTeleport gives the client a held teleport once its chunks are shown. p.mu is held.
func (p *Player) releaseTeleport() {
	h := p.mv.held
	if h == nil || !p.shown(h.pos) && time.Since(h.since) < heldTimeout {
		return
	}
	p.catchUp() // while it still counts as held
	if p.mv.sim.follow && !p.follows() {
		p.mv.sim.follow = false // the blocks are there: it can be run from here
	}
	p.mv.held = nil
	if debugMove {
		p.log.Info("MV held teleport released", "pos", h.pos, "waited", time.Since(h.since).Round(time.Millisecond))
	}
	if m := &p.mv; !m.sim.follow {
		m.yaw, m.pitch = h.yaw, h.pitch
		at, vel := p.placed()
		p.placeAt(at, vel, h.yaw, h.pitch)
		return
	}
	p.placeAt(h.pos, mgl64.Vec3{0, restFall, 0}, h.yaw, h.pitch)
}

// placeAt puts the client at an absolute position (velocity reset); its positions until it
// accepts are ignored.
func (p *Player) placeAt(pos, vel mgl64.Vec3, yaw, pitch float32) {
	m := &p.mv
	m.stats.placed++
	p.excuse()
	id := p.sendPositionVel(pos, vel, yaw, pitch, 0)
	// Corrections of the ticks sent before this one name the old position: they are stale.
	m.barrierTick, m.barrierPos = m.tick, pos
	m.pending = append(m.pending, pendingTeleport{id: id, absolute: true, offset: pos, vel: vel, setsVel: true, tick: m.tick})
	m.pos, m.lastPos = pos, pos
	m.yaw, m.pitch = yaw, pitch
	p.self.pos = pos
	p.sendCentre(pos, false)
}

// correction applies a CorrectPlayerMovePrediction.
func (p *Player) correction(pk *packet.CorrectPlayerMovePrediction) {
	m := &p.mv
	p.syncTick(pk.Tick)
	if pk.PredictionType == packet.PredictionTypeVehicle {
		for _, f := range vehicleCorrectionHooks {
			f(p, pk)
		}
		return
	}
	if p.sleepCorrection(vec64(pk.Position), vec64(pk.Delta)) {
		return
	}
	if p.self.dead {
		// BDS keeps correcting a dead player to where it died (it no longer simulates it):
		// the Java client's body falls on, and nothing is to be done until the respawn.
		return
	}
	srv := vec64(pk.Position).Sub(mgl64.Vec3{0, eyeHeight, 0})
	if pk.Tick <= m.barrierTick && srv.Sub(m.barrierPos).Len() < 0.5 {
		return // the server confirming a teleport the client was already given
	}
	sent, ok := m.sentAt(pk.Tick)
	if !ok {
		sent = m.lastPos
	}
	off := srv.Sub(sent)
	m.corrections++
	m.stats.corrected++
	p.noteCorrection(pk.Tick, srv, vec64(pk.Delta), sent)
	if m.corrections <= 30 || m.corrections%50 == 0 || debugMove {
		p.log.Debug("server corrected our movement", "n", m.corrections, "to", srv, "sent", sent, "off", off.Len(),
			"tick", pk.Tick, "ourTick", m.tick, "known", ok, "onGround", pk.OnGround, "delta", pk.Delta)
	}
	if off.Len() < 1e-3 {
		return // the positions said since already have it
	}
	if !ok || m.sim.follow || m.history[pk.Tick%historyLen].follow {
		// Inputs that had to wait for blocks are run again from here once those are there. After a join only this tells
		// how the server's player really moves: it goes on with the speed it was saved with.
		waited := ok && m.history[pk.Tick%historyLen].waits
		if t := m.sim.since; ok && t != 0 && pk.Tick > t || waited && t == 0 {
			e := &m.history[pk.Tick%historyLen]
			e.srv.Pos, e.srv.Vel, e.srv.OnGround = vec3f(srv), bdsphys.Vec3(pk.Delta), pk.OnGround
			m.sim.since = pk.Tick
		}
		if m.held != nil {
			m.held.pos, m.pos, p.self.pos = srv, srv, srv
		}
		if waited && !m.sim.follow { // the blocks are there by now
			m.sim.since = 0
			for i := pk.Tick + 1; i <= m.tick; i++ {
				if e := &m.history[i%historyLen]; e.tick == i && e.waits {
					e.follow = false
				}
			}
			p.rerun(pk.Tick)
			if m.held != nil {
				return
			}
			if m.away() { // not placed yet: it goes where the server's player is now
				at, vel := p.placed()
				p.placeAt(at, vel, m.yaw, m.pitch)
			} else {
				p.settle()
			}
			return
		}
		if m.held != nil {
			p.catchUp()
			return
		}
		// Nothing was run here: the client moves on from the server's place as it did from its own.
		if off.Len() > bigCorrection || !ok {
			m.sim.srv.Pos, m.sim.srv.Vel, m.sim.srv.OnGround = vec3f(srv), bdsphys.Vec3(pk.Delta), pk.OnGround
			p.placeAt(srv, vec64(pk.Delta), m.yaw, m.pitch)
			return
		}
		for i := range off {
			if math.Abs(off[i]) < 1e-4 {
				off[i] = 0 // the packet's float32 rounding: a client a hair inside the floor sinks through it
			}
		}
		if relaxed() && off[1] < -0.05 {
			p.sinks(srv, vec64(pk.Delta), &off)
			if m.away() {
				return
			}
		}
		if e := &m.history[pk.Tick%historyLen]; relaxed() && e.tick == pk.Tick {
			// The speed goes along as a difference: as it was then, it would undo a jump made since.
			dv := vec64(pk.Delta).Sub(vec3d(e.srv.Vel))
			if m.sim.cli.Vel[1] > 0.1 || dv[1] > -0.1 && dv[1] < 0.1 {
				dv[1] = 0
			}
			p.nudge(off, dv, false)
		} else {
			p.nudge(off, vec64(pk.Delta), true)
		}
		for i := pk.Tick; i <= m.tick; i++ {
			if e := &m.history[i%historyLen]; e.tick == i {
				e.pos = e.pos.Add(off)
				e.srv.Pos = vec3f(e.pos)
			}
		}
		m.lastPos = m.lastPos.Add(off)
		return
	}
	p.serverSaid(pk.Tick, srv, vec64(pk.Delta), pk.OnGround)
	p.settle()
}

// vehicleCorrectionHooks get vehicle corrections (riding: milestone 2).
var vehicleCorrectionHooks []func(p *Player, pk *packet.CorrectPlayerMovePrediction)

// sentAt is the position sent in the input of tick t.
func (m *movement) sentAt(t uint64) (mgl64.Vec3, bool) {
	e := m.history[t%historyLen]
	return e.pos, e.tick == t && t != 0
}

// syncTick moves the input tick up to a tick the server named: it drops input from before it.
func (p *Player) syncTick(t uint64) {
	if t > p.mv.tick {
		p.mv.tick = t
	}
	p.heardTick(t)
}

// heardTick takes from a packet of the server's that names an input how many are under way.
func (p *Player) heardTick(t uint64) {
	if m := &p.mv; t != 0 && t <= m.tick && m.tick-t < historyLen/2 {
		m.srvLag = m.tick - t
	}
}

// movementTick keeps inputs going while the client does not tick: on the loading screen, until it
// says player_loaded. After that only client ticks make inputs (a lagging client must not get
// made-up standing-still ticks the server would correct).
func (p *Player) movementTick() {
	if p.inWaiting || p.javaLoaded || time.Since(p.mv.lastInput) < 250*time.Millisecond {
		return
	}
	p.sendInput()
}

// sendInput sends one PlayerAuthInput from the client's state.
func (p *Player) sendInput() {
	m := &p.mv
	if m.held != nil {
		// Waiting for a teleport's chunks: the player stands still at the target.
		keys, sprinting := m.keys, m.sprinting
		m.keys, m.sprinting, m.onGround, m.hCollision = 0, false, true, false
		defer func() { m.keys, m.sprinting = keys, sprinting }()
	}
	if p.movesLocked() {
		// The server takes no keys from the player, and the client has no speed (crab_gaps.go).
		keys, sprinting := m.keys, m.sprinting
		m.keys, m.sprinting = m.keys&keyShift, false
		defer func() { m.keys, m.sprinting = keys, sprinting }()
	}
	if p.watches != 0 {
		// It looks through another's eyes and stays where it is (crab_spectator.go).
		keys, sprinting := m.keys, m.sprinting
		m.keys, m.sprinting = 0, false
		defer func() { m.keys, m.sprinting = keys, sprinting }()
	}
	if p.self.sleeping {
		// Asleep: no input, at the server's position (sleep.go).
		keys, sprinting := m.keys, m.sprinting
		m.keys, m.sprinting, m.onGround, m.hCollision = 0, false, true, false
		defer func() { m.keys, m.sprinting = keys, sprinting }()
	}
	if len(m.pending) > 0 && m.pending[len(m.pending)-1].absolute {
		// On its way to where the server put it: until it is there no keys are told.
		keys, sprinting := m.keys, m.sprinting
		m.keys, m.sprinting = 0, false
		defer func() { m.keys, m.sprinting = keys, sprinting }()
	}
	r := p.rem
	m.lastInput = time.Now()
	flags := protocol.NewInputFlags(packet.InputFlagCount)
	p.lookGear()
	p.lookSolids()
	delta := p.clientTick() // the client's own way
	w := p.moves()
	easy := relaxed()
	if m.teleported {
		flags.Set(packet.InputFlagHandledTeleport)
		m.teleported = false
	}
	m.tick++

	var mv mgl32.Vec2
	if m.keys&keyForward != 0 {
		mv[1]++
		flags.Set(packet.InputFlagUp)
	}
	if m.keys&keyBackward != 0 {
		mv[1]--
		flags.Set(packet.InputFlagDown)
	}
	if m.keys&keyLeft != 0 {
		mv[0]++
		flags.Set(packet.InputFlagLeft)
	}
	if m.keys&keyRight != 0 {
		mv[0]--
		flags.Set(packet.InputFlagRight)
	}
	if m.keys&keyForward != 0 && m.keys&keyLeft != 0 {
		flags.Set(packet.InputFlagUpLeft)
	}
	if m.keys&keyForward != 0 && m.keys&keyRight != 0 {
		flags.Set(packet.InputFlagUpRight)
	}
	if mv[0] != 0 && mv[1] != 0 {
		mv = mv.Mul(float32(1 / math.Sqrt2))
	}
	// The Java client crouches (and slows its move input) by the shift key of the tick before
	// (LocalPlayer.aiStep sets crouching before it reads the tick's keys); BDS too only sneaks
	// from the input after the one with Sneaking, so the flags go with the key.
	sneaking := m.keys&keyShift != 0 && !p.self.flying
	if m.shiftKey && m.sprinting && !p.self.flying {
		p.stopJavaSprint() // BDS ends a sprint when the player sneaks; Java 26 sprints on
	}
	if sneaking && !m.wasSneaking && m.wasOnGround && !m.onGround && delta[1] > 0 {
		// The key went down in the tick of a jump: the Java client still jumps at full speed and
		// slows from the next tick on, BDS would stop the player before the jump.
		sneaking = false
	}
	if sneaking {
		mv = mv.Mul(sneakInput)
	}
	if p.sneaksLate(w) {
		sneaking = false
	}

	jumpKey := m.keys&keyJump != 0
	// A held jump key on a tick the client stayed on the ground: the Java client waits 10 ticks
	// (noJumpDelay) before it jumps again after a landing, BDS jumps again in the first input
	// with Jumping. It jumped 1-2 ticks early, 0.7 blocks above the client, and was corrected
	// twice per hop (ServerCorrectionPolicy: off by more than the threshold). So BDS hears the
	// jump key only on ticks the client may actually go up.
	// The same when it walks off an edge or up a step meanwhile: only leaving the ground upwards is
	// a jump (BDS jumped off the edge of a slab, a block above the client). Where the key lifts the server's
	// player without a jump (water, ladders, flight) it is told as it is.
	jumped := jumpKey && m.wasOnGround && !m.onGround && delta[1] > 0
	if easy && p.jumpsLate(w) {
		jumpKey, jumped = true, true
	}
	swims := !p.self.flying && w != nil && w.at(vec3d(m.sim.srv.Pos)).Liquid != bdsphys.LiquidNone
	climbs := easy && swims && p.climbsOut(jumpKey)
	if climbs {
		jumpKey = true
	}
	// A rider never leaves the ground itself: the key is the horse's then, which charges its jump while it is held.
	riding := p.ents.ride.uniq != 0
	// The press that opens an elytra is told: BDS opens it by that alone, not by StartGliding.
	opens := m.glideStart && !m.gliding
	heldOnGround := !jumped && !opens && !p.self.flying && !riding && !p.keyLifts(&m.sim.srv, w)
	if jumpKey && !heldOnGround {
		// BDS toggles the flight of a player that may fly itself when JumpDown comes on twice
		// within a few ticks (Bedrock's double tap), without saying so in its abilities. The Java
		// client's own double tap already toggles it (player_abilities, RequestAbility): with
		// both, a double-tap take-off turned flight on and off again and BDS simulated a fall
		// under the flying client (and flew under a client that had landed). So a player that
		// may fly sends no JumpDown; jumping and flying up need Jumping and WantUp only.
		if riding || !p.self.canFly() {
			flags.Set(packet.InputFlagJumpDown)
		}
		flags.Set(packet.InputFlagJumping)
		flags.Set(packet.InputFlagWantUp)
	}
	p.jumpButton(&flags)
	// A jump: the client left the ground going up with the jump key down. The Java client also
	// jumps in the tick it starts flying (a double tap whose second press is on the ground: under
	// a low ceiling, after a short fall); BDS does not jump once it flies, so that take-off is
	// told one input later (below) and BDS gets the jump and its sprint boost first.
	// In water the Java client does no ground jump (it swims up), so BDS must not get one either:
	// a StartJump from the pool floor made it jump 0.42 and land 0.4 blocks above the client.
	if jumped && !riding && !swims && (!p.self.flying || m.flyChange == 1) {
		flags.Set(packet.InputFlagStartJumping)
	}
	m.wasJumpKey = m.keys&keyJump != 0
	m.wasOnGround = m.onGround
	if sneaking {
		flags.Set(packet.InputFlagSneaking)
		flags.Set(packet.InputFlagSneakDown)
		flags.Set(packet.InputFlagSneakCurrentRaw)
		flags.Set(packet.InputFlagWantDown)
	}
	if sneaking && !m.wasSneaking {
		flags.Set(packet.InputFlagStartSneaking)
		flags.Set(packet.InputFlagSneakPressedRaw)
	} else if !sneaking && m.wasSneaking {
		flags.Set(packet.InputFlagStopSneaking)
		flags.Set(packet.InputFlagSneakReleasedRaw)
	}
	m.wasSneaking = sneaking
	m.shiftKey = m.keys&keyShift != 0
	// Flying down: BDS adds -0.15 per tick for WantDownSlow, like Java's sneak key (flying speed
	// x3), but -0.22 for WantDown (VerticalFlySpeedControlSystem), and SneakDown while flying
	// makes it simulate something else again. Up (WantUp, above) is +0.15 on both.
	if m.keys&keyShift != 0 && p.self.flying {
		flags.Set(packet.InputFlagWantDownSlow)
	}
	sprinting := m.sprinting && !climbs
	cutSprint := false
	if sprinting {
		flags.Set(packet.InputFlagSprinting)
		flags.Set(packet.InputFlagSprintDown)
	}
	if sprinting && !m.wasSprinting {
		flags.Set(packet.InputFlagStartSprinting)
	} else if !sprinting && m.wasSprinting {
		// A sprint the Java client ends against a block in the tick it jumps: BDS sometimes
		// boosts that jump and sometimes not (no rule found in the traces, server sprint state
		// included), so the client is left as it is and the correction (nudge: position and
		// velocity) settles it in one step.
		flags.Set(packet.InputFlagStopSprinting)
		// BDS decides the sprint itself and takes no sprint stop from the client: it ends it only
		// when the move input is under 0.7071 forward (or over it sideways), the player cannot
		// sprint, or the axis it moved most along last tick is blocked. Along a wall that axis
		// still moves, so it sprints on for ~20 ticks while the Java client has stopped. A move
		// input cut to 0.70 for this one input ends it there; in the air that input changes the
		// speed by under 0.01 blocks.
		cutSprint = m.sim.srv.Sprinting
	}
	m.wasSprinting = sprinting
	if climbs && m.sim.srv.Swimming {
		flags.Set(packet.InputFlagStopSwimming)
	}
	if m.onGround {
		flags.Set(packet.InputFlagVerticalCollision)
	}
	if m.hCollision {
		flags.Set(packet.InputFlagHorizontalCollision)
	}
	if p.missedSwing(time.Now()) {
		flags.Set(packet.InputFlagMissedSwing)
	}
	m.swungAtAir, m.swingDidSomething = false, false
	flags.Set(packet.InputFlagBlockBreakingDelayEnabled)
	// BDS only flies the player after a RequestAbility (as a Bedrock client sends it); the
	// StartFlying/StopFlying input flags alone are ignored and it simulates a fall.
	// Elytra: what holds where the server's player is taken from the client. Otherwise its own rule counts (glides).
	glided, opened := m.gliding, m.sim.srv.Gliding
	if m.glideStart {
		m.glideStart, m.gliding, glided = false, true, true
	} else if m.gliding && (m.onGround || p.self.flying || riding || p.noElytra() || w != nil && w.at(m.pos).Liquid == bdsphys.LiquidWater) {
		m.gliding = false
	}
	if m.flyChange != 0 && !(m.flyChange == 1 && jumped) {
		if m.flyChange == 1 {
			flags.Set(packet.InputFlagStartFlying)
		} else {
			flags.Set(packet.InputFlagStopFlying)
		}
		r.write(&packet.RequestAbility{Ability: packet.AbilityFlying, Value: m.flyChange == 1})
		m.flyRequested = time.Now()
		m.flyChange = 0
	}

	// BDS brakes a flying player that has no move input hard (horizontal friction x0.375 in
	// creative, x0.75 otherwise, and vertical speed x0.375: VerticalFlySpeedControlSystem), while
	// the Java client glides to a stop (x0.91, x0.6). As long as the client still glides, a move
	// input just over BDS's 0.01 dead zone, alternating in sign so that it adds no speed, keeps
	// BDS gliding with it.
	inMv := mv
	if cutSprint && inMv.Len() > 0.7071 {
		inMv = inMv.Mul(cutInput / inMv.Len())
	}
	if p.self.flying && mv == (mgl32.Vec2{}) && delta.Len() > 1e-4 {
		if m.glideSign >= 0 {
			m.glideSign = -1
		} else {
			m.glideSign = 1
		}
		inMv = mgl32.Vec2{0.0101 * m.glideSign, 0}
	}
	if easy && !cutSprint {
		full := float32(1) // the input before the server slows a sneaking player
		if sneaking {
			full = sneakInput
		}
		m.ease.keys = inMv.Mul(1 / full)
		inMv = p.steer(m.ease.keys, bdsInput(&packet.PlayerAuthInput{Yaw: m.yaw, Pitch: m.pitch}, flags), w).Mul(full)
	}
	analogue := inMv
	if sneaking {
		// BDS moves the player by the analogue vector and slows it for sneaking itself
		// (PlayerMovement::calculateMoveVector): sent slowed, it sneaked at 0.3 of the sneak speed.
		analogue = inMv.Mul(1 / sneakInput)
	}
	yaw, pitch := m.yaw, m.pitch
	look := lookVec(yaw, pitch)
	pk := &packet.PlayerAuthInput{
		Pitch:              pitch,
		Yaw:                yaw,
		HeadYaw:            yaw,
		MoveVector:         inMv,
		RawMoveVector:      analogue,
		AnalogueMoveVector: analogue,
		InputMode:          packet.InputModeMouse,
		PlayMode:           packet.PlayModeScreen, // what a Windows PC sends
		InteractionModel:   packet.InteractionModelCrosshair,
		InteractPitch:      pitch,
		InteractYaw:        yaw,
		Tick:               m.tick,
		CameraOrientation:  vec32(look),
	}
	pos := p.serverTick(bdsInput(pk, flags))
	if easy {
		if !cutSprint {
			m.sim.last.Move = [2]float32(m.ease.keys) // what comes next is guessed from the keys, not from the steering
		}
		p.missedJump(jumped)
	}
	p.countMove()
	p.keepAttackSpeed()
	p.glides(&flags, glided, opened)
	if p.self.sleeping {
		pos = m.sleepAt.Sub(mgl64.Vec3{0, eyeHeight, 0})
		m.lastPos = pos
	}
	pk.Position, pk.Delta = vec32(pos.Add(mgl64.Vec3{0, eyeHeight, 0})), vec32(pos.Sub(m.lastPos))
	if flags.Load(packet.InputFlagHandledTeleport) {
		pk.Delta = mgl32.Vec3{}
	}
	m.lastPos, m.fresh = pos, false
	for _, h := range inputHooks {
		h(p, pk, &flags)
	}
	pk.InputData = flags
	if debugMove {
		p.debugInput(pk)
	}
	r.write(pk)
	for _, after := range p.afterInput {
		r.write(after)
	}
	p.afterInput = p.afterInput[:0]
	if m.sim.arc > 0 {
		m.sim.arc--
	}
	p.settle()
	if debugChunks && m.tick%40 == 0 {
		p.log.Debug("input", "tick", m.tick, "pos", pos, "keys", m.keys)
	}
}

// glides tells of the elytra as BDS itself opened or folded it in this input. BDS only compares that with its own;
// when it does not glide while the client does, it lets the player fall and boosts no rocket. client: the Java client
// glides, server: BDS did before.
func (p *Player) glides(flags *protocol.InputFlags, client, server bool) {
	m := &p.mv
	now := m.sim.srv.Gliding
	if m.sim.follow {
		now = m.gliding
	}
	switch {
	case now && !server:
		flags.Set(packet.InputFlagStartGliding)
	case !now && server:
		flags.Set(packet.InputFlagStopGliding)
	}
	m.gliding = client && now
	if client && !now {
		// A Java server ends the glide: the client keeps it (and its diving pose, on the ground too)
		// until the server's entity data clears the fall-flying bit.
		p.sendSelfSharedFlags()
	}
}

// sneaksLate: BDS does not let a sneaking player move at all that already hangs out too far over an edge, so it
// hears of the sneaking once there is ground under its player again.
func (p *Player) sneaksLate(w *moveWorld) bool {
	m := &p.mv
	s := &m.sim.srv
	switch {
	case m.keys&keyShift == 0 || w == nil || p.self.flying || !s.OnGround:
		m.sneakLate = false
	case bdsphys.Stands(*s, bedrockStepHeight, w):
		m.sneakLate = false
	default:
		m.sneakLate = m.sneakLate || !m.shiftKey
	}
	return m.sneakLate
}

// lookVec is the direction of a look (yaw, pitch in degrees, Minecraft's convention).
func lookVec(yaw, pitch float32) mgl64.Vec3 {
	y, pt := float64(yaw)*math.Pi/180, float64(pitch)*math.Pi/180
	return mgl64.Vec3{-math.Cos(pt) * math.Sin(y), -math.Sin(pt), math.Cos(pt) * math.Cos(y)}
}
