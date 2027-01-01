package bridge

import (
	"fmt"
	"slices"
	"testing"

	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"delta/core/internal/javaphys"
)

// A rocket used on an elytra pushes both players in the same inputs, whatever the way to the client takes: no
// throw forward.
func TestLoopRocket(t *testing.T) {
	for _, c := range []struct {
		name  string
		again int // ticks after the first rocket a second one is used (0: none)
	}{{"one rocket", 0}, {"a second while it pushes", 10}, {"and one as it ends", 24}, {"and one after it", 45}} {
		for _, lag := range [][2]int{{0, 0}, {1, 1}, {2, 4}, {4, 6}, {3, 12}} {
			m := map[[3]int]string{}
			box(m, "stone", 0, 63, 0, 15, 63, 15)
			l := newLoop(t, m, mgl64.Vec3{8.5, 64, 2.5}, lag[0], lag[1])
			p := l.p
			for x := int32(-1); x <= 3; x++ { // room to fly on
				for z := int32(-1); z <= 30; z++ {
					if at := (ChunkPos{x, z}); p.world.cols[at] == nil {
						p.world.cols[at] = &column{c: chunk.New(p.world.reg, p.world.r)}
					}
					p.world.cols[ChunkPos{x, z}].sent = true
				}
			}
			p.win = newWindows(p)
			p.rem.gd.Items = append(p.rem.gd.Items, protocol.ItemEntry{Name: "minecraft:elytra", RuntimeID: 21},
				protocol.ItemEntry{Name: "minecraft:firework_rocket", RuntimeID: 22})
			p.win.auth[slotKey{protocol.ContainerArmor, 1}] = protocol.ItemInstance{StackNetworkID: 1,
				Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: 21}, Count: 1}}
			p.win.auth[slotKey{protocol.ContainerHotBar, 0}] = protocol.ItemInstance{StackNetworkID: 2,
				Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: 22}, Count: 16}}
			l.pitch = -5
			start := mgl64.Vec3{8.5, 120, 2.5}
			l.cli.Pos, l.cli.OnGround, l.said = javaphys.Vec3(start), false, start
			l.srv.Pos, l.srv.OnGround = vec3f(start), false
			p.mv.reset(start, 0, 0)
			p.mv.sim.cli.OnGround, p.mv.sim.srv.OnGround, p.mv.onGround = false, false, false

			const pushes = 25
			take, last := l.take, p.mv.tick
			l.take = func() []*packet.PlayerAuthInput {
				for _, pk := range p.rem.testOut {
					switch pk := pk.(type) {
					case *packet.PlayerAuthInput:
						last = pk.Tick
					case *packet.InventoryTransaction: // the use: the server pushes from the input after
						l.rockets, l.rocketTicks = append(l.rockets, last), pushes
						if l.last == last {
							l.rocket = last
							l.boost()
						}
					}
				}
				return take()
			}
			early := 0.0 // the largest step while the rocket starts
			for i := range 130 {
				if l.keys = 0; i == 8 {
					l.keys = keyJump
					l.cli.Gliding = true
					javaIn(t, p, latest.ServerboundPlayPlayerCommand, func(w *wire.Writer) {
						w.VarInt(1)
						w.VarInt(latest.PlayerCommandStartFallFlying)
						w.VarInt(0)
					})
				}
				if i == 30 || c.again != 0 && i == 30+c.again {
					javaIn(t, p, latest.ServerboundPlayUseItem, func(w *wire.Writer) {
						w.VarInt(0)
						w.VarInt(1)
						w.Float32(0)
						w.Float32(0)
					})
				}
				l.step(false)
				if loopShow {
					fmt.Printf("%3d cli %.3f %.4f srv %.3f %.4f tp %d boost %d/%d\n", l.n, l.cli.Pos, l.cli.Vel, l.srv.Pos, l.srv.Vel, l.teleports, p.mv.boost.from, p.mv.boost.end)
				}
				if i >= 30 {
					early = max(early, l.worstMove)
				}
			}
			slices.Sort(l.boosted)
			apart := 0 // inputs only one of the two was pushed in
			for _, i := range l.boosted {
				if !slices.Contains(l.pushed, i) {
					apart++
				}
			}
			for _, i := range l.pushed {
				if !slices.Contains(l.boosted, i) {
					apart++
				}
			}
			fmt.Printf("rocket %-24s lag %v: pushed %d/%d, only one %d, largest step %.3f, %d teleports, %d corrections, apart %.3f\n",
				c.name, lag, len(l.boosted), len(l.pushed), apart, early, l.teleports, l.corrections, l.tail)
			if len(l.boosted) < pushes || apart > 1 || early > 0.3 || l.corrections > 0 || p.mv.boost.rocket != 0 {
				t.Errorf("%s, lag %v: pushed %d and %d, %d apart, step %.2f, %d corrections, rocket %d",
					c.name, lag, len(l.boosted), len(l.pushed), apart, early, l.corrections, p.mv.boost.rocket)
			}
		}
	}
}
