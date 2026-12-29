package bridge

import (
	"testing"

	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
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

// A rider's jump key is the horse's: it is told as long as it is held, and is no jump of the player.
func TestRiderHoldsJump(t *testing.T) {
	for _, mode := range []int32{GameSurvival, GameCreative} {
		p, take := movePlayer(t)
		p.self.mode = mode
		tick(t, p, 0, mgl64.Vec3{0.5, 64, 0.5}, 0, 0, true)
		p.ents.ride.uniq = 7
		take()
		for i, key := range []byte{keyJump, keyJump, keyJump, 0} {
			tick(t, p, key, mgl64.Vec3{0.5, 64, 0.5}, 0, 0, true)
			f := take()[0].InputData
			for _, flag := range []int{packet.InputFlagJumping, packet.InputFlagJumpDown, packet.InputFlagJumpCurrentRaw} {
				if f.Load(flag) != (key != 0) {
					t.Errorf("mode %d, tick %d: flag %d is %v", mode, i, flag, f.Load(flag))
				}
			}
			if f.Load(packet.InputFlagStartJumping) {
				t.Errorf("mode %d, tick %d: the rider jumps", mode, i)
			}
			if f.Load(packet.InputFlagJumpPressedRaw) != (i == 0) || f.Load(packet.InputFlagJumpReleasedRaw) != (i == 3) {
				t.Errorf("mode %d, tick %d: pressed or released at the wrong time", mode, i)
			}
		}
	}
}

// A glide ends for the server when the player mounts, or its elytra comes off or wears out; for the Java client too.
// A jump press in the air ends it for a Bedrock client only, so the server does not hear of it.
func TestGlideEnds(t *testing.T) {
	ids := map[string]int32{"minecraft:elytra": 21, "minecraft:iron_chestplate": 22}
	wear := func(p *Player, name string, damage int32) {
		rid := ids[name]
		st := protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: rid}, Count: 1, NBTData: map[string]any{"Damage": damage}}
		p.win.auth[slotKey{protocol.ContainerArmor, 1}] = protocol.ItemInstance{StackNetworkID: 1, Stack: st}
	}
	for _, c := range []struct {
		name string
		keys byte
		do   func(p *Player)
		ends bool
	}{
		{"nothing happens", 0, func(p *Player) {}, false},
		{"jump pressed again", keyJump, func(p *Player) {}, false},
		{"mounts", 0, func(p *Player) { p.ents.ride.uniq = 7 }, true},
		{"elytra taken off", 0, func(p *Player) { p.win.auth[slotKey{protocol.ContainerArmor, 1}] = protocol.ItemInstance{} }, true},
		{"chestplate instead", 0, func(p *Player) { wear(p, "minecraft:iron_chestplate", 0) }, true},
		{"nearly worn out", 0, func(p *Player) { wear(p, "minecraft:elytra", 430) }, false},
		{"worn out", 0, func(p *Player) { wear(p, "minecraft:elytra", 431) }, true},
	} {
		p, take := movePlayer(t)
		p.win = newWindows(p)
		for name, id := range ids {
			p.rem.gd.Items = append(p.rem.gd.Items, protocol.ItemEntry{Name: name, RuntimeID: int16(id)})
		}
		wear(p, "minecraft:elytra", 0)
		tick(t, p, 0, mgl64.Vec3{0.5, 100, 0.5}, 0, 0, false)
		p.mv.glideStart = true
		tick(t, p, 0, mgl64.Vec3{0.5, 99.9, 0.5}, 0, 0, false)
		tick(t, p, 0, mgl64.Vec3{0.5, 99.8, 0.5}, 0, 0, false)
		if !p.mv.gliding {
			t.Fatal("does not glide")
		}
		take()
		c.do(p)
		tick(t, p, c.keys, mgl64.Vec3{0.5, 99.7, 0.5}, 0, 0, false)
		f := take()[0].InputData
		if f.Load(packet.InputFlagStopGliding) != c.ends || p.mv.gliding == c.ends {
			t.Errorf("%s: StopGliding %v, still gliding %v", c.name, f.Load(packet.InputFlagStopGliding), p.mv.gliding)
		}
		if f.Load(packet.InputFlagJumpPressedRaw) || f.Load(packet.InputFlagJumpDown) {
			t.Errorf("%s: the server hears of the jump key", c.name)
		}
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

// BDS opens an elytra from a fresh press of the jump key in the air and from nothing else, so the input that opens
// it has all the flags of the key. Another press in survival mode would fold it there, which Java does not know.
func TestGlideFlags(t *testing.T) {
	for _, mode := range []int32{GameSurvival, GameCreative} {
		p, take := movePlayer(t)
		p.self.mode = mode
		p.win = newWindows(p)
		p.rem.gd.Items = append(p.rem.gd.Items, protocol.ItemEntry{Name: "minecraft:elytra", RuntimeID: 21})
		p.win.auth[slotKey{protocol.ContainerArmor, 1}] = protocol.ItemInstance{StackNetworkID: 1,
			Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: 21}, Count: 1}}
		y := 100.0
		in := func(keys byte) protocol.InputFlags {
			y -= 0.1
			tick(t, p, keys, mgl64.Vec3{0.5, y, 0.5}, 0, 0, false)
			return take()[0].InputData
		}
		in(0)
		p.mv.glideStart = true
		f := in(keyJump)
		for name, flag := range map[string]int{"Jumping": packet.InputFlagJumping, "WantUp": packet.InputFlagWantUp,
			"JumpCurrentRaw": packet.InputFlagJumpCurrentRaw, "JumpPressedRaw": packet.InputFlagJumpPressedRaw, "StartGliding": packet.InputFlagStartGliding} {
			if !f.Load(flag) {
				t.Errorf("mode %d: opened without %s", mode, name)
			}
		}
		if f.Load(packet.InputFlagJumpDown) != (mode == GameSurvival) {
			t.Errorf("mode %d: JumpDown %v", mode, f.Load(packet.InputFlagJumpDown))
		}
		for i, keys := range []byte{keyJump, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, keyJump, keyJump, 0} {
			f := in(keys)
			if f.Load(packet.InputFlagJumping) || f.Load(packet.InputFlagJumpDown) || f.Load(packet.InputFlagJumpPressedRaw) || f.Load(packet.InputFlagStopGliding) {
				t.Errorf("mode %d, %d ticks later: the server hears of the jump key", mode, i+1)
			}
		}
		if !p.mv.gliding {
			t.Errorf("mode %d: does not glide on", mode)
		}
	}
}
