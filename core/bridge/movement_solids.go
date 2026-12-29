package bridge

import (
	"math"
	"strings"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/sandertv/gophertunnel/minecraft/protocol"

	"delta/core/internal/bdsphys"
	"delta/core/internal/blocks"
	"delta/core/internal/javaphys"
)

// What stops or moves a player and is no block: boats, shulkers, happy ghasts, and what a piston moves.

// solids are the boxes of entities near the player, for each game.
type solids struct {
	bds  []bdsphys.Box
	java []javaphys.Box
	near bool // one is within two blocks: BDS lets the client's place count for more
}

// solidReach is how far from the player entities are looked at.
const solidReach = 8

// lookSolids takes in the entities around the player for this tick.
func (p *Player) lookSolids() {
	m := &p.mv
	o := &m.solids
	*o = solids{bds: o.bds[:0:0], java: o.java[:0:0]}
	at := m.sim.srv.Pos
	for _, e := range p.ents.shown {
		if e.dead || e.pos.Sub(vec3d(at)).Len() > solidReach {
			continue
		}
		var b bdsphys.Box
		var j javaphys.Box
		w, h := float64(metaFloat(e.meta, protocol.EntityDataKeyWidth)), float64(metaFloat(e.meta, protocol.EntityDataKeyHeight))
		switch e.bedrock {
		case "minecraft:boat", "minecraft:chest_boat":
			if w == 0 || h == 0 {
				w, h = 1.4, 0.455
			}
			b, j = around(e.pos, w, h), javaphys.Box(around64(e.pos, 1.375, 0.5625))
		case "minecraft:shulker":
			// It gets longer as it opens, away from what it sits on.
			open := 0.5 - math.Sin((0.5+float64(metaInt(e.meta, protocol.EntityDataKeyPeekID))/100)*math.Pi)*0.5
			f := around64(e.pos, 1, 1)
			switch metaInt(e.meta, protocol.EntityDataKeyAttachFace) {
			case 1:
				f[1] -= open
			case 2:
				f[5] += open
			case 3:
				f[2] -= open
			case 4:
				f[3] += open
			case 5:
				f[0] -= open
			default:
				f[4] += open
			}
			j = javaphys.Box(f)
			for i := range f {
				b[i] = float32(f[i])
			}
		case "minecraft:happy_ghast":
			if e.flag(protocol.EntityDataFlagBaby) || e.vel.Len() > 1e-3 {
				continue
			}
			if w == 0 || h == 0 {
				w, h = 4, 4
			}
			b, j = around(e.pos, w, h), javaphys.Box(around64(e.pos, w, h))
		default:
			continue
		}
		o.bds, o.java = append(o.bds, b), append(o.java, j)
		near := true
		for a := range 3 {
			lo, hi := at[a]-0.3-2, at[a]+0.3+2
			if a == 1 {
				lo, hi = at[a]-2, at[a]+1.8+2
			}
			near = near && b[a] < hi && b[a+3] > lo
		}
		o.near = o.near || near
	}
}

func around64(at mgl64.Vec3, w, h float64) [6]float64 {
	return [6]float64{at[0] - w/2, at[1], at[2] - w/2, at[0] + w/2, at[1] + h, at[2] + w/2}
}

func around(at mgl64.Vec3, w, h float64) (b bdsphys.Box) {
	for i, v := range around64(at, w, h) {
		b[i] = float32(v)
	}
	return b
}

// pistonRun is a piston on the move. A step is half a block; it takes two, in one tick each.
type pistonRun struct {
	pos   cube.Pos
	dir   [3]int // the way it faces
	out   bool
	first uint64 // the input with its first step
}

// pistonKept is how many inputs after the start the blocks are still taken from the block entities: the
// server puts the real ones there soon after the last step.
const pistonKept = 6

// States of a piston's block entity.
const (
	pistonExpanding  = 1
	pistonRetracting = 3
)

func init() {
	blockEntityHooks = append(blockEntityHooks, (*Player).pistonData)
}

// pistonData sees a piston start. The server's player has had the first step in the input it took next.
func (p *Player) pistonData(pos cube.Pos, be map[string]any) {
	w, m := p.world, &p.mv
	id, _ := be["id"].(string)
	st, ok := nbtNum(be["State"])
	if id != "PistonArm" || !ok || st != pistonExpanding && st != pistonRetracting || !m.sim.known {
		return
	}
	if at := vec3d(m.sim.srv.Pos); at.Sub(mgl64.Vec3{float64(pos[0]), float64(pos[1]), float64(pos[2])}).Len() > 18 {
		return // it moves 12 blocks at most
	}
	i, ok := w.Block(pos)
	if !ok || !strings.HasSuffix(w.pal.Name(i), "piston") {
		return
	}
	s := w.pal.Java(i, false)
	face, _ := blocks.JavaBlockOf(s).Get(s, "facing")
	r := pistonRun{pos: pos, out: st == pistonExpanding, first: max(m.tick+1, m.srvLag) - m.srvLag}
	switch face {
	case "down":
		r.dir[1] = -1
	case "up":
		r.dir[1] = 1
	case "north":
		r.dir[2] = -1
	case "south":
		r.dir[2] = 1
	case "west":
		r.dir[0] = -1
	case "east":
		r.dir[0] = 1
	default:
		return
	}
	keep := m.pistons[:0]
	for _, o := range m.pistons {
		if o.pos == pos && o.out == r.out && r.first < o.first+pistonKept {
			return // told again on its way
		}
		if m.tick < o.first+pistonKept+m.srvLag {
			keep = append(keep, o)
		}
	}
	m.pistons = append(keep, r)
	for t := r.first; t <= m.tick; t++ {
		if e := &m.history[t%historyLen]; e.tick == t {
			e.in.Pistons, e.moving = p.pistonsAt(t)
			e.in.Solids = append(e.in.Solids[:len(e.in.Solids):len(e.in.Solids)], e.moving...)
		}
	}
	if r.first <= m.tick {
		p.rerun(r.first - 1)
	}
}

// pistonsAt gives the steps of pistons in input t and where what they move is after them.
func (p *Player) pistonsAt(t uint64) (steps []bdsphys.Piston, boxes []bdsphys.Box) {
	for _, r := range p.mv.pistons {
		if t < r.first || t >= r.first+pistonKept {
			continue
		}
		n := min(int(t-r.first)+1, 2) // steps done
		was, is := float32(n-1)/2, float32(n)/2
		way := bdsphys.Vec3{float32(r.dir[0]), float32(r.dir[1]), float32(r.dir[2])}
		move := way
		if !r.out {
			was, is = 1-was, 1-is
			move = bdsphys.Vec3{-way[0], -way[1], -way[2]}
		}
		stepping := t < r.first+2
		off := func(b bdsphys.Box, at cube.Pos, k float32) bdsphys.Box {
			for a := range 3 {
				v := float32(at[a]) + way[a]*k
				b[a], b[a+3] = b[a]+v, b[a+3]+v
			}
			return b
		}
		moved := p.pistonMoves(r)
		for _, o := range moved {
			from, to := was, is
			if r.out {
				from, to = from-1, to-1
			}
			for _, b := range o.boxes {
				to := off(b, o.at, to)
				if boxes = append(boxes, to); stepping {
					steps = append(steps, bdsphys.Piston{From: off(b, o.at, from), To: to, Dir: move, Slime: o.slime})
				}
			}
		}
		if head := off(bdsphys.Box{0, 0, 0, 1, 1, 1}, r.pos, is); stepping {
			steps = append(steps, bdsphys.Piston{From: head, To: head, Dir: move, Head: true})
		}
	}
	return steps, boxes
}

type movingBlock struct {
	at    cube.Pos // where it goes
	boxes []bdsphys.Box
	slime bool
}

// pistonMoves are the blocks a piston moves, the farthest along the motion first.
func (p *Player) pistonMoves(r pistonRun) (out []movingBlock) {
	w, bw := p.world, p.moves()
	if bw == nil {
		return nil
	}
	along := func(at cube.Pos) int {
		v := at[0]*r.dir[0] + at[1]*r.dir[1] + at[2]*r.dir[2]
		if !r.out {
			v = -v
		}
		return v
	}
	c := chunkOf(r.pos)
	for x := c[0] - 1; x <= c[0]+1; x++ {
		for z := c[1] - 1; z <= c[1]+1; z++ {
			col := w.cols[ChunkPos{x, z}]
			if col == nil {
				continue
			}
			for at, be := range col.be {
				if id, _ := be["id"].(string); id != "MovingBlock" {
					continue
				}
				if i, ok := w.Block(at); !ok || w.pal.Name(i) != "minecraft:moving_block" {
					continue
				}
				var from cube.Pos
				for a, k := range [3]string{"pistonPosX", "pistonPosY", "pistonPosZ"} {
					n, _ := nbtNum(be[k])
					from[a] = int(n)
				}
				if from != r.pos {
					continue
				}
				o := movingBlock{at: at, boxes: []bdsphys.Box{{0, 0, 0, 1, 1, 1}}}
				if b, _ := be["movingBlock"].(map[string]any); b != nil {
					name, _ := b["name"].(string)
					states, _ := b["states"].(map[string]any)
					if states == nil {
						states = map[string]any{}
					}
					o.slime = name == "minecraft:slime"
					if i, ok := w.pal.Lookup(name, states); ok {
						o.boxes = bw.of(i).Boxes
					}
				}
				at := 0
				for at < len(out) && along(out[at].at) >= along(o.at) {
					at++
				}
				out = append(out[:at], append([]movingBlock{o}, out[at:]...)...)
			}
		}
	}
	return out
}

// pistonShoved reports whether a piston has moved something near the player in the last ticks: a place the
// server sends then is where that left it, not a teleport.
func (p *Player) pistonShoved() bool {
	m := &p.mv
	for _, r := range m.pistons {
		if m.tick < r.first+pistonKept+m.srvLag+2 {
			return true
		}
	}
	return false
}
