package bridge

import (
	"testing"

	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/wire"
	"github.com/go-gl/mathgl/mgl64"
)

// A client moved back a little at a wall walks up to it again in the same tick and does not say so. One
// that stays where it was put does say so.
func TestQuietBack(t *testing.T) {
	p, _ := movePlayer(t)
	stoneFloor(t, p)
	m := &p.mv
	wall, back := mgl64.Vec3{8.5, 64, 8.7}, mgl64.Vec3{8.5, 64, 8.67}
	m.reset(wall, 0, 0)
	shift := func() {
		for i := 0; i < 3; i++ {
			tick(t, p, 0, wall, 0, 0, true)
		}
		p.moveClient(back.Sub(wall), mgl64.Vec3{}, relDX|relDY|relDZ)
		isAt(t, "before the answer", m.pos, back)
		id := m.pending[0].id
		javaIn(t, p, latest.ServerboundPlayAcceptTeleportation, func(w *wire.Writer) { w.VarInt(id) })
		javaIn(t, p, latest.ServerboundPlayMovePlayerPosRot, func(w *wire.Writer) { movePacket(w, back, 0, 0) })
	}
	shift()
	javaIn(t, p, latest.ServerboundPlayClientTickEnd, nil)
	isAt(t, "back at the wall", m.pos, wall)
	if !m.onGround {
		t.Error("in the air")
	}
	javaIn(t, p, latest.ServerboundPlayClientTickEnd, nil)
	isAt(t, "a tick later", m.pos, wall)

	shift()
	tick(t, p, 0, back, 0, 0, true)
	isAt(t, "where it was put", m.pos, back)
}
