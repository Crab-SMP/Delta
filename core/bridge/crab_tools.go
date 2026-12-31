package bridge

import (
	"math"
	"strconv"
	"strings"
	"time"

	"delta/core/internal/blocks"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// Custom tools dig by their minecraft:digger component, and every weapon recharges at its own speed: a Java
// server tells the client the attack speed of what it holds, the client does not work it out itself.

// cooldownTag is the add-on's item tag with a weapon's recharge time in ticks.
const cooldownTag = "bf:cooldown_"

var javaAttackSpeeds = map[string]float64{
	"sword": 1.6, "pickaxe": 1.2, "shovel": 1, "trident": 1.1, "mace": 0.6,
	"wooden_axe": 0.8, "stone_axe": 0.8, "copper_axe": 0.8, "iron_axe": 0.9, "golden_axe": 1, "diamond_axe": 1, "netherite_axe": 1,
	"wooden_hoe": 1, "golden_hoe": 1, "stone_hoe": 2, "copper_hoe": 2, "iron_hoe": 3, "diamond_hoe": 4, "netherite_hoe": 4,
	"wooden_spear": 1.54, "stone_spear": 1.33, "copper_spear": 1.18, "iron_spear": 1.05, "golden_spear": 1.05, "diamond_spear": 0.95, "netherite_spear": 0.87,
}

const handAttackSpeed = 4

// digSpeed is the speed most blocks of a minecraft:digger component are dug at (0: none).
func digSpeed(data map[string]any) float64 {
	list, _ := findAny(findMap(data, "minecraft:digger"), "destroy_speeds").([]any)
	count, best, speed := map[float64]int{}, 0, 0.0
	for _, e := range list {
		m, _ := e.(map[string]any)
		if v, ok := nbtFloat(m["speed"]); ok {
			if count[v]++; count[v] > best {
				best, speed = count[v], v
			}
		}
	}
	return speed
}

// taggedAttackSpeed is the attack speed of an item with a cooldown tag anywhere in its data (0: none).
func taggedAttackSpeed(v any, depth int) float64 {
	if depth > 12 {
		return 0
	}
	switch t := v.(type) {
	case string:
		if n, ok := strings.CutPrefix(t, cooldownTag); ok {
			if ticks, err := strconv.Atoi(n); err == nil && ticks > 0 {
				return 20 / float64(ticks)
			}
		}
	case map[string]any:
		for _, x := range t {
			if s := taggedAttackSpeed(x, depth+1); s > 0 {
				return s
			}
		}
	case []any:
		for _, x := range t {
			if s := taggedAttackSpeed(x, depth+1); s > 0 {
				return s
			}
		}
	}
	return 0
}

// ownTool reports whether an item is an add-on's.
func ownTool(name string) bool { return name != "" && !strings.HasPrefix(name, "minecraft:") }

// toolIn is toolOf for any stack, custom items included.
func (p *Player) toolIn(st protocol.ItemStack) (kind, level int, speed float64) {
	name := p.stackName(st)
	if !ownTool(name) {
		return toolOf(name)
	}
	base := toolBase(name)
	if base == "" {
		return -1, 0, 1
	}
	kind, level, speed = toolOf(base)
	if c, ok := p.items().custom[st.NetworkID]; ok && c.digSpeed > 0 {
		speed = c.digSpeed
	}
	return kind, level, speed
}

// weaponSpeed is the attack speed of an item by name.
func (p *Player) weaponSpeed(st protocol.ItemStack) float64 {
	name := p.stackName(st)
	if name == "" {
		return handAttackSpeed
	}
	base := toolBase(name)
	if s, ok := javaAttackSpeeds[base]; ok {
		return s
	}
	if _, kind, ok := strings.Cut(base, "_"); ok {
		if s, ok := javaAttackSpeeds[kind]; ok {
			return s
		}
	}
	if c, ok := p.items().custom[st.NetworkID]; ok && c.attackSpeed > 0 {
		return c.attackSpeed
	}
	return handAttackSpeed
}

// attackSpeed is what the client recharges its attacks at: Java's own numbers for the held item when the server
// fights by Java's cooldown (option attack_cooldown = "java"), else so fast that it is always charged, as on Bedrock.
func (p *Player) attackSpeed() float64 {
	if option("attack_cooldown", "") != "java" {
		return noAttackCooldown
	}
	s := p.weaponSpeed(p.HeldItem().Stack)
	s *= (1 + 0.1*float64(p.effectLevel(effectHaste))) * math.Max(0, 1-0.1*float64(p.effectLevel(effectMiningFatigue)))
	return math.Max(s, 0.05)
}

// keepAttackSpeed tells the client when what it holds recharges at another speed.
func (p *Player) keepAttackSpeed() {
	if s := p.attackSpeed(); p.self.sentAttack != 0 && s != p.self.sentAttack {
		p.self.sentAttack = s
		p.sendAttributes([]string{"minecraft:attack_speed"}, []float64{s})
	}
}

// brokenBlock is the last block that was told to be broken, to notice when the server puts it back.
type brokenBlock struct {
	pos   protocol.BlockPos
	at    time.Time
	name  string
	tool  string
	ticks int
	air   bool
	told  int
}

func (p *Player) noteBroken(pos protocol.BlockPos, ticks int) {
	b := &p.win.act.broken
	p.mv.stats.broken++
	b.pos, b.at, b.ticks, b.tool = pos, time.Now(), ticks, p.stackName(p.HeldItem().Stack)
	b.air = !p.mv.onGround
	b.name = ""
	if p.world == nil {
		return
	}
	if i, ok := p.world.Block(cube.Pos{int(pos[0]), int(pos[1]), int(pos[2])}); ok {
		b.name = p.rem.pal.Name(i)
	}
}

// noteUpdate compares a block the server sends with the one just broken.
func (p *Player) noteUpdate(pos protocol.BlockPos, rid uint32) {
	b := &p.win.act.broken
	if b.name == "" || pos != b.pos || time.Since(b.at) > 2*time.Second || p.blockNameOf(int32(rid)) != b.name {
		return
	}
	p.mv.stats.refused++
	if b.told < 20 {
		b.told++
		p.log.Info("block came back", "block", b.name, "tool", b.tool, "ticks", b.ticks, "in_air", b.air)
	}
	b.name = ""
}

// softBlock reports whether a block breaks at once for everyone (grass, flowers). It wears no tool: the server refuses
// a request that says so, and puts the block back.
func (p *Player) softBlock(pos protocol.BlockPos) bool {
	if p.world == nil {
		return false
	}
	i, ok := p.world.Block(cube.Pos{int(pos[0]), int(pos[1]), int(pos[2])})
	if !ok {
		return false
	}
	info, ok := blocks.Break(p.rem.pal.Name(i))
	return ok && info.Hardness == 0
}

// forgotten shows the client its inventory and selected slot again. A Java client makes a new player for every respawn
// packet (another dimension, a death), with nothing in its slots; the server, which knows of no such thing, sends its
// items only when they change.
func (w *Windows) forgotten() {
	if w == nil || w.p.rem == nil || w.p.inWaiting {
		return
	}
	w.dirty = true
	w.p.sendHeldSlot(w.held)
}
