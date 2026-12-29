package bridge

import (
	"testing"

	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// blockPlayer is a movePlayer in a loaded chunk with these blocks (names without a namespace).
func blockPlayer(t *testing.T, blocks map[[3]int]string) (*Player, func() []*packet.PlayerAuthInput) {
	t.Helper()
	p, take := movePlayer(t)
	p.world.cols[ChunkPos{0, 0}] = &column{c: chunk.New(p.world.reg, p.world.r)}
	for at, name := range blocks {
		var state map[string]any
		switch name {
		case "ladder":
			state = map[string]any{"facing_direction": int32(2)}
		case "water":
			state = map[string]any{"liquid_depth": int32(0)}
		case "chest":
			state = map[string]any{"minecraft:cardinal_direction": "north"}
		}
		i, ok := p.rem.pal.Lookup("minecraft:"+name, state)
		if !ok {
			t.Fatalf("no block %s", name)
		}
		c := ChunkPos{int32(at[0] >> 4), int32(at[2] >> 4)}
		if p.world.cols[c] == nil {
			p.world.cols[c] = &column{c: chunk.New(p.world.reg, p.world.r)}
		}
		p.world.cols[c].c.SetBlock(uint8(at[0]&15), int16(at[1]), uint8(at[2]&15), 0, i)
	}
	return p, take
}

func floor(name string, y int) map[[3]int]string {
	m := map[[3]int]string{}
	for x := 0; x < 16; x++ {
		for z := 0; z < 16; z++ {
			m[[3]int{x, y, z}] = name
		}
	}
	return m
}

func reported(in *packet.PlayerAuthInput) mgl64.Vec3 {
	return vec64(in.Position).Sub(mgl64.Vec3{0, eyeHeight, 0})
}

// The jump key held while the client walks off an edge, or stands, is no jump for BDS.
func TestHeldJumpOnlyWhenGoingUp(t *testing.T) {
	p, take := movePlayer(t)
	tick(t, p, keyForward, mgl64.Vec3{0.5, 64, 0.5}, 0, 0, true)
	take()
	tick(t, p, keyForward|keyJump, mgl64.Vec3{0.5, 63.92, 0.8}, 0, 0, false)
	if in := take()[0]; in.InputData.Load(packet.InputFlagJumping) || in.InputData.Load(packet.InputFlagStartJumping) {
		t.Error("walking off an edge with the key held: a jump")
	}
	p, take = movePlayer(t)
	tick(t, p, keyForward, mgl64.Vec3{0.5, 64, 0.5}, 0, 0, true)
	take()
	tick(t, p, keyForward|keyJump, mgl64.Vec3{0.5, 64.42, 0.8}, 0, 0, false)
	if in := take()[0]; !in.InputData.Load(packet.InputFlagJumping) || !in.InputData.Load(packet.InputFlagStartJumping) {
		t.Error("a jump without Jumping and StartJumping")
	}
}

// The sneak key of a jump's own tick reaches BDS a tick later: it would stop the player.
func TestSneakInJumpTick(t *testing.T) {
	p, take := movePlayer(t)
	tick(t, p, keyForward, mgl64.Vec3{0.5, 64, 0.5}, 0, 0, true)
	tick(t, p, keyForward|keyJump|keyShift, mgl64.Vec3{0.5, 64.42, 0.8}, 0, 0, false)
	tick(t, p, keyForward|keyJump|keyShift, mgl64.Vec3{0.5, 64.7532, 1}, 0, 0, false)
	in := take()
	if in[1].InputData.Load(packet.InputFlagSneaking) || in[1].MoveVector[1] != 1 {
		t.Errorf("the jump's tick sneaks (move %v)", in[1].MoveVector)
	}
	if !in[2].InputData.Load(packet.InputFlagSneaking) || !in[2].InputData.Load(packet.InputFlagStartSneaking) {
		t.Error("the tick after it does not")
	}
}
