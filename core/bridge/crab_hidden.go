package bridge

import (
	"strings"
	"sync"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/sandertv/gophertunnel/minecraft/protocol"

	"delta/core/internal/blocks"
)

// Ores nobody can see are not told: an ore with a solid block on all six sides goes to the client as the stone around
// it, so an X-ray client or a see-through pack finds nothing there. It is shown once a side is free, and a little
// earlier, when the player starts on a block next to it. The bridge itself keeps the real blocks.

// oreKinds is, by palette index, the block an ore looks like while it is hidden and 1 (0: no ore).
type oreKinds struct {
	as    []uint32
	solid []bool
}

var oreTables sync.Map // *blocks.Palette -> *oreKinds

func oresOf(pal *blocks.Palette) *oreKinds {
	if v, ok := oreTables.Load(pal); ok {
		return v.(*oreKinds)
	}
	k := &oreKinds{as: make([]uint32, len(pal.States)), solid: make([]bool, len(pal.States))}
	host := func(name string, props map[string]any) uint32 {
		i, ok := pal.Lookup("minecraft:"+name, props)
		if !ok {
			return 0
		}
		return i + 1
	}
	stone, deep, nether := host("stone", map[string]any{}), host("deepslate", map[string]any{"pillar_axis": "y"}), host("netherrack", map[string]any{})
	if deep == 0 {
		deep = stone
	}
	for i := range k.as {
		idx := uint32(i)
		k.solid[i] = pal.FullSolid(idx) && pal.Filter(idx) == 15
		n := strings.TrimPrefix(pal.Name(idx), "minecraft:")
		switch {
		case n == "ancient_debris", n == "nether_gold_ore", n == "quartz_ore":
			k.as[i] = nether
		case !strings.HasSuffix(n, "_ore") || strings.Contains(n, ":"):
		case strings.Contains(n, "deepslate"):
			k.as[i] = deep
		default:
			k.as[i] = stone
		}
	}
	v, _ := oreTables.LoadOrStore(pal, k)
	return v.(*oreKinds)
}

var oreSides = [6]cube.Pos{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}

// hidden reports whether the ore at pos is closed in. A neighbour column that is not there yet counts as solid:
// columnBeside looks again when it comes.
func (w *World) hidden(k *oreKinds, pos cube.Pos) bool {
	for _, d := range oreSides {
		o := pos.Add(d)
		if o[1] < w.r.Min() {
			continue
		}
		b, in := w.Block(o)
		if !in {
			continue
		}
		if o[1] > w.r.Max() || !k.isSolid(b) {
			return false
		}
	}
	return true
}

func hidesOres() bool { return settingOn(modOres) }

// disguise is what the client is told of the block idx at pos.
func (w *World) disguise(idx uint32, pos cube.Pos) uint32 {
	if !w.hides {
		return idx
	}
	if k := oresOf(w.pal); int(idx) < len(k.as) && k.as[idx] != 0 && w.hidden(k, pos) {
		return k.as[idx] - 1
	}
	return idx
}

// showOres shows the ores beside pos. started: the block there is still whole, the player has begun to break it.
func (p *Player) showOres(pos cube.Pos, started bool) {
	w := p.world
	if w == nil || !w.hides {
		return
	}
	k := oresOf(w.pal)
	for _, d := range oreSides {
		o := pos.Add(d)
		b, in := w.Block(o)
		if !in || o.OutOfBounds(w.r) || int(b) >= len(k.as) || k.as[b] == 0 {
			continue
		}
		col := w.cols[chunkOf(o)]
		if !col.sent || started && !w.hidden(k, o) {
			continue
		}
		java, _ := w.pal.JavaFor(p.ver())
		p.sendBlockUpdateRaw(o[0], o[1], o[2], java[b])
	}
}

// digShows shows what is behind a block the player starts to break, so that it does not turn into an ore in front of
// their eyes. Only for a block that can be reached and seen, else asking would be a way to look for ores.
func (p *Player) digShows(at protocol.BlockPos) {
	w := p.world
	if w == nil || !w.hides {
		return
	}
	pos := cube.Pos{int(at[0]), int(at[1]), int(at[2])}
	k := oresOf(w.pal)
	if p.blockAway(pos) > javaBlockReach+blockSlack || w.hidden(k, pos) {
		return
	}
	p.showOres(pos, true)
}

// columnBeside shows the ores at the edge of columns the client has that turn out to be open to the one that came.
func (p *Player) columnBeside(pos ChunkPos) {
	w := p.world
	if !w.hides {
		return
	}
	k := oresOf(w.pal)
	for _, d := range [4]ChunkPos{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
		at := ChunkPos{pos[0] + d[0], pos[1] + d[1]}
		col := w.cols[at]
		if col == nil || !col.sent || !col.blind {
			continue
		}
		for i, sub := range col.c.Sub() {
			if sub.Empty() || !k.in(sub.Layer(0).Palette().Len(), sub.Layer(0).Palette().Value) {
				continue
			}
			for y := 0; y < 16; y++ {
				for j := 0; j < 16; j++ {
					x, z := j, j
					switch {
					case d[0] == -1:
						x = 15
					case d[0] == 1:
						x = 0
					case d[1] == -1:
						z = 15
					default:
						z = 0
					}
					b := sub.Layer(0).At(byte(x), byte(y), byte(z))
					if int(b) >= len(k.as) || k.as[b] == 0 {
						continue
					}
					o := cube.Pos{int(at[0])<<4 | x, w.r.Min() + i*16 + y, int(at[1])<<4 | z}
					if beside, in := w.Block(o.Add(cube.Pos{-int(d[0]), 0, -int(d[1])})); in && !k.isSolid(beside) {
						java, _ := w.pal.JavaFor(p.ver())
						p.sendBlockUpdateRaw(o[0], o[1], o[2], java[b])
					}
				}
			}
		}
	}
}

// isSolid reports whether nothing is seen through a block.
func (k *oreKinds) isSolid(b uint32) bool { return int(b) < len(k.solid) && k.solid[b] }

// in reports whether a section's palette has an ore.
func (k *oreKinds) in(n int, value func(uint16) uint32) bool {
	for i := range n {
		if v := value(uint16(i)); int(v) < len(k.as) && k.as[v] != 0 {
			return true
		}
	}
	return false
}
