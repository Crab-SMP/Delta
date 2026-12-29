package bridge

import (
	"testing"

	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// A jump key held through a fall and a landing is not told to BDS, which would jump from where it
// already stands; in powder snow it is, since it pulls the player up there.
func TestHeldJumpWhileFalling(t *testing.T) {
	for _, block := range []string{"", "powder_snow"} {
		b := floor("stone", 63)
		for _, y := range []int{64, 65, 66} {
			if block != "" {
				b[[3]int{5, y, 5}] = block
			}
		}
		p, take := blockPlayer(t, b)
		p.mv.reset(mgl64.Vec3{5.5, 64.8, 5.5}, 0, 0)
		tick(t, p, keyJump, mgl64.Vec3{5.5, 64.5, 5.5}, 0, 0, false)
		tick(t, p, keyJump, mgl64.Vec3{5.5, 64.1, 5.5}, 0, 0, false)
		tick(t, p, keyJump, mgl64.Vec3{5.5, 64, 5.5}, 0, 0, true)
		for i, in := range take() {
			if got := in.InputData.Load(packet.InputFlagJumping); got != (block == "powder_snow") {
				t.Errorf("%q tick %d: Jumping %v", block, i, got)
			}
		}
	}
}

// Flying down onto the ground with the sneak key held ends the flight; BDS lets the player slide
// on then, so the Java client keeps its speed. On the ground the same key stops both.
func TestSneakWhenLanding(t *testing.T) {
	for _, stood := range []bool{false, true} {
		p, take := movePlayer(t)
		p.self.mode, p.self.mayFly = GameCreative, true
		tick(t, p, keyForward, mgl64.Vec3{0.5, 64, 0.5}, 0, 0, stood)
		take()
		p.java.out = nil
		tick(t, p, keyForward|keyShift, mgl64.Vec3{0.5, 64, 0.9}, 0, 0, true)
		stopped := false
		for _, o := range p.java.out {
			stopped = stopped || o.id == latest.ClientboundPlayPlayerPosition
		}
		if stopped != stood {
			t.Errorf("stood %v: client stopped %v", stood, stopped)
		}
	}
}

// BDS answers a request to fly with the abilities the Java client already has: they are not sent
// back, as the client may have stopped flying since. What the server itself changes is.
func TestAbilitiesAnswer(t *testing.T) {
	p, _ := movePlayer(t)
	p.self.mode, p.self.mayFly, p.self.flySpeed = GameCreative, true, 0.05
	answer := func(values uint32) (sent bool) {
		p.java.out = nil
		p.dispatchBedrock(&packet.UpdateAbilities{AbilityData: protocol.AbilityData{EntityUniqueID: p.rem.gd.EntityUniqueID,
			Layers: []protocol.AbilityLayer{{Type: protocol.AbilityLayerTypeBase, Values: values, FlySpeed: 0.05}}}})
		for _, o := range p.java.out {
			sent = sent || o.id == latest.ClientboundPlayPlayerAbilities
		}
		return sent
	}
	fly := func(f byte) {
		javaIn(t, p, latest.ServerboundPlayPlayerAbilities, func(w *wire.Writer) { w.Byte(f) })
		tick(t, p, 0, mgl64.Vec3{0.5, 65, 0.5}, 0, 0, false)
	}
	fly(2)
	if answer(protocol.AbilityMayFly|protocol.AbilityFlying) || !p.self.flying {
		t.Error("the answer to the start went back to the client")
	}
	fly(0)
	if answer(protocol.AbilityMayFly|protocol.AbilityFlying) || p.self.flying {
		t.Error("a late answer to the start undid the stop")
	}
	if !answer(0) || p.self.canFly() && p.self.mode == GameSurvival {
		t.Error("the client did not hear that it may not fly")
	}
}
