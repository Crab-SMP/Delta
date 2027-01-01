package bridge

import (
	"math"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"

	"delta/core/internal/bdsphys"
	"delta/core/internal/blocks"
	"delta/core/internal/javaphys"
)

// The two games' own movement (internal/bdsphys, internal/javaphys) on the bridge's world and player.

// moveWorld gives both the blocks. What they need of each palette entry is kept.
type moveWorld struct {
	w     *World
	pal   *blocks.Palette
	known map[uint32]moveBlock
	// unknown: a block was looked at whose boxes are not known, or one that is not there yet.
	unknown bool
}

type moveBlock struct {
	javaphys.Block
	unknown bool
}

func (b *moveWorld) of(i uint32) moveBlock {
	o, ok := b.known[i]
	if !ok && b.pal.Name(i) == "minecraft:moving_block" {
		b.known[i], ok = o, true // its box moves: see pistonsAt
	}
	if !ok {
		var shape bool
		if o.Block, shape = javaphys.FromPalette(b.pal, i); !shape && o.Solid {
			o.unknown = true
			o.Boxes, o.Shape = []bdsphys.Box{{0, 0, 0, 1, 1, 1}}, []javaphys.Box{{0, 0, 0, 1, 1, 1}}
		}
		b.known[i] = o
	}
	return o
}

func (b *moveWorld) JavaBlock(x, y, z int) javaphys.Block {
	pos := cube.Pos{x, y, z}
	air := javaphys.Block{Block: bdsphys.Block{Air: true}}
	if pos.OutOfBounds(b.w.r) {
		return air
	}
	i, ok := b.w.Block(pos)
	if !ok {
		b.unknown = true
		return air
	}
	o := b.of(i)
	b.unknown = b.unknown || o.unknown
	if o.Liquid == bdsphys.LiquidNone && !o.Air {
		// Water in the same place as the block.
		if j := b.w.cols[chunkOf(pos)].c.Block(uint8(x&15), int16(y), uint8(z&15), 1); j != b.w.pal.Air {
			l := b.of(j)
			o.Liquid, o.Depth = l.Liquid, l.Depth
		}
	}
	return o.Block
}

func (b *moveWorld) Block(x, y, z int) bdsphys.Block { return b.JavaBlock(x, y, z).Block }

// moves gives the world for a step, nil without one.
func (p *Player) moves() *moveWorld {
	if p.world == nil || p.rem == nil {
		return nil
	}
	if p.bds.known == nil || p.bds.w != p.world || p.bds.pal != p.rem.pal {
		p.bds = moveWorld{w: p.world, pal: p.rem.pal, known: map[uint32]moveBlock{}}
	}
	return &p.bds
}

func (b *moveWorld) at(v mgl64.Vec3) javaphys.Block {
	return b.JavaBlock(int(math.Floor(v[0])), int(math.Floor(v[1])), int(math.Floor(v[2])))
}

// Bedrock's numbers of the effects that change the movement.
const (
	effectJumpBoost   = 8
	effectLevitation  = 24
	effectSlowFalling = 27
	effectWeaving     = 33
)

func (p *Player) bdsAttributes() bdsphys.Attributes {
	at := bdsphys.Default()
	at.Speed = float32(p.self.speed)
	at.Creative = p.self.mode == GameCreative
	if p.self.flySpeed > 0 {
		at.FlySpeed = p.self.flySpeed
	}
	level := func(id int32) uint8 { return uint8(min(p.effectLevel(id), 255)) }
	at.JumpBoost, at.Levitation, at.SlowFalling = level(effectJumpBoost), level(effectLevitation), level(effectSlowFalling)
	g := p.mv.gear
	at.DepthStrider, at.SwiftSneak, at.SoulSpeed, at.LeatherBoots = g.strider, g.swiftSneak, g.soulSpeed, g.leather
	at.Weaving = level(effectWeaving) > 0
	if p.win != nil { // only one that is known of: any jump key in the air opens it
		_, known := p.win.auth[slotKey{protocol.ContainerArmor, 1}]
		at.Elytra = known && !p.noElytra()
	}
	return at
}

// Bedrock's numbers of the enchantments that change the movement.
const (
	enchDepthStrider = 7
	enchSoulSpeed    = 36
	enchSwiftSneak   = 37
)

// moveGear is what the player wears that changes how it moves.
type moveGear struct {
	strider, soulSpeed, swiftSneak uint8
	leather                        bool
}

// lookGear takes in what the player wears now. The Java client has the enchantments' effects as attributes.
func (p *Player) lookGear() {
	if p.win == nil {
		return
	}
	legs, boots := p.win.auth[slotKey{protocol.ContainerArmor, 2}].Stack, p.win.auth[slotKey{protocol.ContainerArmor, 3}].Stack
	var g moveGear
	if legs.Count > 0 {
		g.swiftSneak = uint8(enchantLevel(legs, enchSwiftSneak))
	}
	if boots.Count > 0 {
		g.strider, g.soulSpeed = uint8(min(enchantLevel(boots, enchDepthStrider), 3)), uint8(enchantLevel(boots, enchSoulSpeed))
		g.leather = p.itemName(boots.NetworkID) == "minecraft:leather_boots"
	}
	if g != p.mv.gear {
		p.mv.gear = g
		p.sendMovementAttributes()
	}
}

// noElytra reports whether nothing on the player's back glides: the elytra came off, or is worn out.
func (p *Player) noElytra() bool {
	if p.win == nil {
		return false
	}
	it, known := p.win.auth[slotKey{protocol.ContainerArmor, 1}]
	if !known {
		return false
	}
	st := it.Stack
	most := p.maxDamage(st)
	return st.Count == 0 || p.itemName(st.NetworkID) != "minecraft:elytra" || most > 0 && damageOf(st) >= most-1
}

// sneakSpeed, waterEfficiency and moveEfficiency are the Java attributes the gear makes.
func (g moveGear) sneakSpeed() float64      { return min(bedrockSneakSpeed+0.15*float64(g.swiftSneak), 1) }
func (g moveGear) waterEfficiency() float64 { return float64(g.strider) / 3 }
func (g moveGear) moveEfficiency() float64 {
	if g.soulSpeed > 0 {
		return 1
	}
	return 0
}

// efficiency is the movement efficiency that makes the client keep that part of its speed on a block that slows
// it (0: what the gear gives).
func (g moveGear) efficiency(keeps float64) float64 {
	if keeps == 0 {
		return g.moveEfficiency()
	}
	return (keeps - 0.4) / 0.6
}

func (p *Player) javaAttributes() javaphys.Attributes {
	at := javaphys.Default()
	at.Speed = float64(p.self.speed) * (1 + p.mv.pace.off)
	at.Creative = p.self.mode == GameCreative
	if p.self.flySpeed > 0 {
		at.FlySpeed = float64(p.self.flySpeed)
	}
	at.HopKey = p.ver().Protocol >= 778
	g := p.mv.gear
	at.SneakSpeed, at.WaterEfficiency, at.Boots = g.sneakSpeed(), g.waterEfficiency(), g.leather
	at.MoveEfficiency = g.efficiency(p.mv.pace.keeps)
	at.JumpBoost, at.Levitation, at.SlowFalling = p.effectLevel(effectJumpBoost), p.effectLevel(effectLevitation), p.effectLevel(effectSlowFalling)
	return at
}

func vec3f(v mgl64.Vec3) bdsphys.Vec3 {
	return bdsphys.Vec3{float32(v[0]), float32(v[1]), float32(v[2])}
}

func vec3d(v bdsphys.Vec3) mgl64.Vec3 {
	return mgl64.Vec3{float64(v[0]), float64(v[1]), float64(v[2])}
}

// bdsInput is what the server's movement takes from an input packet.
func bdsInput(pk *packet.PlayerAuthInput, flags protocol.InputFlags) bdsphys.Input {
	has := flags.Load
	return bdsphys.Input{
		Move: pk.AnalogueMoveVector, Yaw: pk.Yaw, Pitch: pk.Pitch,
		Jump: has(packet.InputFlagJumping), Sneak: has(packet.InputFlagSneakDown), SprintDown: has(packet.InputFlagSprintDown),
		StartSprint: has(packet.InputFlagStartSprinting), StopSprint: has(packet.InputFlagStopSprinting),
		StartSneak: has(packet.InputFlagSneaking), StopSneak: !has(packet.InputFlagSneaking),
		StartSwim: has(packet.InputFlagStartSwimming), StopSwim: has(packet.InputFlagStopSwimming),
		StartFly: has(packet.InputFlagStartFlying), StopFly: has(packet.InputFlagStopFlying),
		Ascend: has(packet.InputFlagWantUp), Descend: has(packet.InputFlagWantDown),
		AscendSlow: has(packet.InputFlagWantUpSlow), DescendSlow: has(packet.InputFlagWantDownSlow),
		AscendBlock: has(packet.InputFlagAscendBlock), DescendBlock: has(packet.InputFlagDescendBlock),
		CollidedXZ: has(packet.InputFlagHorizontalCollision), CollidedY: has(packet.InputFlagVerticalCollision),
	}
}
