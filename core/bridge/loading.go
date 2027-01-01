package bridge

// The game's loading screen, as the server sees it. A vanilla client that has spawned still loads
// the world for some seconds: it stands at its spawn point sending one bare PlayerAuthInput a tick,
// and only then says the loading screen ended and it is initialised. The same is sent here, also
// while the server's packs are converted, which can take half a minute. Proxies that check what a
// client does (Verixen) disconnect one that is initialised at once, or silent. Recorded from a
// Windows 1.26.70 client.

import (
	"math/rand/v2"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const (
	// loadFirstTick is the tick of the game's first input.
	loadFirstTick = 4
	// loadMinInputs is the shortest loading screen, plus up to loadSpread (the recording had 191):
	// a real one never takes the same time twice.
	loadMinInputs = 60
	loadSpread    = 60
	// loadMaxInputs ends it for a Java client that never says it loaded.
	loadMaxInputs = 20 * 30
)

// loading is the state of a connection's loading screen. It belongs to the goroutine of
// startLoading until stopLoading, and to p.mu afterwards.
type loading struct {
	on     bool
	inputs int
	min    int
	// at is where the server has the player, as it is told in the inputs. The Java client may fall
	// meanwhile, in a world it has not loaded.
	at [3]float32
	stop   chan struct{}
	done   chan struct{}
}

// startLoading keeps the connection's inputs going until the player is put on it.
func (r *Remote) startLoading() {
	r.load = loading{on: true, min: loadMinInputs + rand.IntN(loadSpread), at: vec32(vec64(r.gd.PlayerPosition)), stop: make(chan struct{}), done: make(chan struct{})}
	stop, done := r.load.stop, r.load.done
	goSafe("loading screen", func() {
		defer close(done)
		t := time.NewTicker(50 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-r.done:
				return
			case <-t.C:
				r.loadingInput(r.load.at, false)
				r.cache.flush(r.write)
			}
		}
	}, nil)
}

// stopLoading ends the goroutine of startLoading: p.tick sends the inputs from here.
func (r *Remote) stopLoading() {
	if r.load.stop == nil {
		return
	}
	close(r.load.stop)
	<-r.load.done
	r.load.stop = nil
}

// loadingInput sends one tick of the loading screen.
func (r *Remote) loadingInput(pos [3]float32, teleported bool) {
	flags := protocol.NewInputFlags(packet.InputFlagCount)
	flags.Set(packet.InputFlagBlockBreakingDelayEnabled)
	if teleported {
		flags.Set(packet.InputFlagHandledTeleport)
	}
	r.write(&packet.PlayerAuthInput{
		Position:         pos,
		InputData:        flags,
		InputMode:        packet.InputModeMouse,
		PlayMode:         packet.PlayModeNormal, // the game says "screen" only once it is in the world
		InteractionModel: packet.InteractionModelTouch,
		Tick:             uint64(loadFirstTick + r.load.inputs),
	})
	r.load.inputs++
	if r.load.inputs == 2 {
		// The game clears its aim assist a second time after two inputs.
		r.write(&packet.ClientCameraAimAssist{Action: packet.ClientCameraAimAssistActionClear})
	}
}

// loadingTick is a tick of the loading screen of the player's connection. It ends it once the Java
// client has loaded the world. p.mu is held.
func (p *Player) loadingTick() {
	r := p.rem
	r.loadingInput(r.load.at, p.mv.teleported)
	p.mv.teleported = false
	p.mv.tick = max(p.mv.tick, uint64(loadFirstTick+r.load.inputs-1))
	if r.load.inputs < r.load.min || !p.javaLoaded && r.load.inputs < loadMaxInputs {
		return
	}
	r.load.on = false
	p.mv.lastInput = time.Now()
	p.mv.joinUntil = p.mv.tick + joinInputs
	if r.conn != nil {
		if err := r.conn.FinishSpawn(); err != nil {
			r.log.Debug("finish spawn", "err", err)
		}
	}
	p.log.Debug("loading screen over", "inputs", r.load.inputs)
}
