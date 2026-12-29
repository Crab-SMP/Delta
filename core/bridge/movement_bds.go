package bridge

import (
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/go-gl/mathgl/mgl64"

	"delta/core/internal/bdsphys"
	"delta/core/internal/blocks"
)

// The server's own movement (internal/bdsphys) run on the bridge's world and player.

// bdsWorld gives bdsphys the blocks. What it needs of each palette entry is kept.
type bdsWorld struct {
	w     *World
	pal   *blocks.Palette
	known map[uint32]bdsphys.Block
}

func (b *bdsWorld) of(i uint32) bdsphys.Block {
	o, ok := b.known[i]
	if !ok {
		var shape bool
		if o, shape = bdsphys.FromPalette(b.pal, i); !shape && o.Solid {
			o.Boxes = []bdsphys.Box{{0, 0, 0, 1, 1, 1}}
		}
		b.known[i] = o
	}
	return o
}

func (b *bdsWorld) Block(x, y, z int) bdsphys.Block {
	pos := cube.Pos{x, y, z}
	i, ok := b.w.Block(pos)
	if !ok {
		return bdsphys.Block{Air: true}
	}
	o := b.of(i)
	if o.Liquid == bdsphys.LiquidNone && !o.Air && !pos.OutOfBounds(b.w.r) {
		// Water in the same place as the block.
		if j := b.w.cols[chunkOf(pos)].c.Block(uint8(x&15), int16(y), uint8(z&15), 1); j != b.w.pal.Air {
			l := b.of(j)
			o.Liquid, o.Depth = l.Liquid, l.Depth
		}
	}
	return o
}

// Bedrock's numbers of the effects that change the movement.
const (
	effectJumpBoost   = 8
	effectLevitation  = 24
	effectSlowFalling = 27
)

func (p *Player) bdsAttributes() bdsphys.Attributes {
	at := bdsphys.Default()
	at.Speed = float32(p.self.speed)
	at.Creative = p.self.mode == GameCreative
	level := func(id int32) uint8 { return uint8(min(p.effectLevel(id), 255)) }
	at.JumpBoost, at.Levitation, at.SlowFalling = level(effectJumpBoost), level(effectLevitation), level(effectSlowFalling)
	return at
}

func vec3f(v mgl64.Vec3) bdsphys.Vec3 {
	return bdsphys.Vec3{float32(v[0]), float32(v[1]), float32(v[2])}
}

func vec3d(v bdsphys.Vec3) mgl64.Vec3 {
	return mgl64.Vec3{float64(v[0]), float64(v[1]), float64(v[2])}
}

// moveInput is what an input made the server's player do.
type moveInput struct {
	move                [2]float64 // left and forward, up to a length of 1, not slowed for sneaking
	yaw, pitch          float32
	sprint, sneak, jump bool
}

// stepAhead moves the server's player by one input.
func (p *Player) stepAhead(a *ahead, in moveInput) {
	if p.world == nil || p.rem == nil {
		return
	}
	if p.bds.known == nil || p.bds.w != p.world || p.bds.pal != p.rem.pal {
		p.bds = bdsWorld{w: p.world, pal: p.rem.pal, known: map[uint32]bdsphys.Block{}}
	}
	s := &a.body
	if s.Height == 0 {
		*s = bdsphys.State{Width: 0.6, Height: 1.8, Sneaking: in.sneak}
	}
	// Somebody may have put it elsewhere since.
	if vec3d(s.Pos) != a.pos {
		s.Pos = vec3f(a.pos)
	}
	if vec3d(s.Vel) != a.vel {
		s.Vel = vec3f(a.vel)
	}
	s.OnGround, s.Sprinting = a.ground, in.sprint
	input := bdsphys.Input{Move: [2]float32{float32(in.move[0]), float32(in.move[1])}, Yaw: in.yaw, Pitch: in.pitch,
		Jump: in.jump, Sneak: in.sneak, StartSneak: in.sneak && !s.Sneaking, StopSneak: !in.sneak && s.Sneaking}
	at := p.bdsAttributes()
	*s = bdsphys.Step(*s, &input, &at, &p.bds)
	a.pos, a.vel, a.ground = vec3d(s.Pos), vec3d(s.Vel), s.OnGround
}
