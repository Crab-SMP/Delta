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

// A client walks into a chest, whose box is wider on BDS, and goes on pressing against it while the small
// teleports are on their way: it is never told to be in the chest or past it.
// speed 0: the reckoned speed is wrong all the time.
func TestAgainstChest(t *testing.T) {
	blocks := floor("stone", 63)
	blocks[[3]int{8, 64, 10}] = "chest"
	const face = 10.025 - bodyHalf // BDS's
	for lag := 1; lag <= 5; lag++ {
		for n := range 30 {
			start, speed := 7+0.02*float64(n/2), 0.1*float64(n%2)
			p, take := blockPlayer(t, blocks)
			p.self.speed = speed
			m := &p.mv
			type tp struct {
				at  int
				id  int32
				pos mgl64.Vec3
				vel mgl64.Vec3
			}
			var way []tp
			pos, vel := mgl64.Vec3{8.5, 64, start}, 0.0
			m.reset(pos, 0, 0)
			m.tpLag = float64(lag)
			for range 3 {
				tick(t, p, 0, pos, 0, 0, true)
			}
			take()
			p.java.out = nil
			said := pos
			worst := 0.0
			for i := 0; i < 40; i++ {
				for len(way) > 0 && way[0].at <= i {
					w := way[0]
					way = way[1:]
					pos, vel = pos.Add(w.pos), vel+w.vel[2]
					javaIn(t, p, latest.ServerboundPlayAcceptTeleportation, func(o *wire.Writer) { o.VarInt(w.id) })
					javaIn(t, p, latest.ServerboundPlayMovePlayerPosRot, func(o *wire.Writer) { movePacket(o, pos, 0, 0) })
				}
				m.sprinting = i%4 != 3 // as the client does at a wall
				v := vel + p.mv.javaAccel()[2]*groundAccel
				if m.sprinting {
					v = vel + p.mv.javaAccel()[2]*1.3*groundAccel
				}
				javaIn(t, p, latest.ServerboundPlayPlayerInput, func(o *wire.Writer) { o.Byte(keyForward) })
				p.boxesNear(pos, mgl64.Vec3{0, 0, v})
				got := sweep(p.mv.col.near[1], pos, mgl64.Vec3{0, 0, v}, [3]int{1, 2, 0})
				flags := byte(1)
				vel = got[2] * groundDrag
				if got[2] < v-collideEps {
					flags, vel = 3, 0
				}
				pos = pos.Add(got)
				if pos.Sub(said).Len() > 2e-4 {
					said = pos
					javaIn(t, p, latest.ServerboundPlayMovePlayerPos, func(o *wire.Writer) {
						o.Float64(pos[0])
						o.Float64(pos[1])
						o.Float64(pos[2])
						o.Byte(flags)
					})
				}
				javaIn(t, p, latest.ServerboundPlayClientTickEnd, nil)
				for _, in := range take() {
					worst = max(worst, reported(in)[2])
				}
				for _, o := range p.java.out {
					if o.id != latest.ClientboundPlayPlayerPosition {
						continue
					}
					r := wire.NewReader(o.w.B)
					w := tp{at: i + lag, id: r.VarInt()}
					w.pos = mgl64.Vec3{r.Float64(), r.Float64(), r.Float64()}
					w.vel = mgl64.Vec3{r.Float64(), r.Float64(), r.Float64()}
					way = append(way, w)
				}
				p.java.out = nil
			}
			if worst > face+1e-3 {
				t.Errorf("lag %d, speed %.1f, from %.2f: told %.3f, the chest ends the way at %.3f", lag, speed, start, worst, face)
			}
		}
	}
}
