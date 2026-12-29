package blocks

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"io"
	"math"
	"sort"
	"sync"
)

// The collision boxes of every vanilla state in both games, for the movement code: Bedrock's (BDS) and
// those of the Java state it is shown as. The two differ for chests, honey, lecterns, dragon eggs and more.
//
// shapes.bin.gz, little endian: u32 states, u16 pairs, for each pair the Bedrock boxes and the Java boxes
// (u8 count, 6 float32 each), then a u16 pair number for every state in the order of block_states.nbt. It
// has to be made again with that file (NOTES.md, Movement); a file of another length is not used.
//
//go:embed shapes.bin.gz
var shapesFile []byte

// Box is a collision box in its block: min x, y, z, max x, y, z.
type Box [6]float64

type shapePair struct{ bedrock, java []Box }

type shapeTable struct {
	hashes []uint32 // sorted
	pair   []uint16
	pairs  []shapePair
}

var shapes = sync.OnceValue(func() *shapeTable {
	t := &shapeTable{}
	zr, err := gzip.NewReader(bytes.NewReader(shapesFile))
	if err != nil {
		return t
	}
	b, err := io.ReadAll(zr)
	if err != nil || len(b) < 6 {
		return t
	}
	n, pairs := int(binary.LittleEndian.Uint32(b)), int(binary.LittleEndian.Uint16(b[4:]))
	states := vanilla()
	if n != len(states) {
		return t
	}
	b = b[6:]
	boxes := func() []Box {
		out := make([]Box, b[0])
		b = b[1:]
		for i := range out {
			for k := range out[i] {
				out[i][k] = math.Round(float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))*1e5) / 1e5
				b = b[4:]
			}
		}
		return out
	}
	t.pairs = make([]shapePair, pairs)
	for i := range t.pairs {
		t.pairs[i] = shapePair{bedrock: boxes(), java: boxes()}
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool { return states[order[i]].Hash < states[order[j]].Hash })
	t.hashes, t.pair = make([]uint32, n), make([]uint16, n)
	for i, s := range order {
		t.hashes[i], t.pair[i] = states[s].Hash, binary.LittleEndian.Uint16(b[2*s:])
	}
	return t
})

// noBoxes are the blocks whose boxes are not known here.
var noBoxes = map[string]bool{
	// They depend on the player or the moment.
	"minecraft:scaffolding": true, "minecraft:powder_snow": true, "minecraft:moving_block": true,
	// Their place in the block is moved about by the position, in another way in each game.
	"minecraft:pointed_dripstone": true, "minecraft:sulfur_spike": true, "minecraft:bamboo": true,
	// BDS's is wider than Java's; how much is not measured.
	"minecraft:chorus_plant": true,
}

// Boxes are the collision boxes of index i on BDS and on the Java client. ok is false when they are not
// known: custom blocks, and blocks whose boxes depend on the player. The slices are shared: read only.
func (p *Palette) Boxes(i uint32) (bedrock, java []Box, ok bool) {
	if int(i) >= len(p.States) || i == p.Air {
		return nil, nil, true
	}
	s := &p.States[i]
	if s.Custom || noBoxes[s.Name] {
		return nil, nil, false
	}
	t := shapes()
	k := sort.Search(len(t.hashes), func(k int) bool { return t.hashes[k] >= s.Hash })
	if k == len(t.hashes) || t.hashes[k] != s.Hash {
		return nil, nil, false
	}
	pair := t.pairs[t.pair[k]]
	return pair.bedrock, pair.java, true
}
