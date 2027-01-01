package bridge

// The client blob cache. A signed-in dial tells the server it keeps chunk data, as the game does
// (ClientCacheStatus): LevelChunk and SubChunk then name their data by hash, the client answers
// which of them it holds and the server sends the others. The packets are made whole here, before
// the translator sees them.

import (
	"bytes"
	"slices"
	"sync"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// blobCacheBytes is the size the kept blobs are trimmed to, the oldest first.
const blobCacheBytes = 64 << 20

// blobCache is one connection's cache: the server counts what it sent per connection.
type blobCache struct {
	blobs map[uint64][]byte
	order []uint64 // oldest first
	size  int
	// waiting are the packets from the first that misses a blob on, in the order they came: a
	// later change to the world must not pass the chunk it changes.
	waiting []waitingPacket

	// What the server still has to be told, guarded by qmu: flush is called by another goroutine
	// while a connection loads. asked are the blobs reported missing that have not come.
	qmu       sync.Mutex
	miss, hit []uint64
	asked     map[uint64]bool
}

// blobStatusMax is the most blobs the game names in one ClientCacheBlobStatus.
const blobStatusMax = 4095

// flush tells the server about the blobs it named since the last call, in one packet. It is called
// once a tick, as the game does: one packet for every chunk, a hundred at once after a join, got
// players disconnected by a proxy.
func (c *blobCache) flush(send func(packet.Packet)) {
	c.qmu.Lock()
	miss := min(len(c.miss), blobStatusMax)
	hit := min(len(c.hit), blobStatusMax-miss)
	st := &packet.ClientCacheBlobStatus{MissHashes: c.miss[:miss:miss], HitHashes: c.hit[:hit:hit]}
	c.miss, c.hit = c.miss[miss:], c.hit[hit:]
	c.qmu.Unlock()
	if miss+hit != 0 {
		send(st)
	}
}

type waitingPacket struct {
	pk   packet.Packet
	need []uint64
}

// feed takes the server's next packet: handle gets every packet in order, whole. A packet that has
// to wait is handed over by a later call. What the server is told about the blobs it named is
// queued for flush.
func (c *blobCache) feed(pk packet.Packet, handle func(packet.Packet)) {
	var need []uint64
	switch pk := pk.(type) {
	case *packet.ClientCacheMissResponse:
		for _, b := range pk.Blobs {
			c.keep(b.Hash, b.Payload)
		}
		c.release(handle)
		return
	case *packet.LevelChunk:
		if pk.CacheEnabled {
			need = pk.BlobHashes
		}
	case *packet.SubChunk:
		if pk.CacheEnabled {
			for _, e := range pk.SubChunkEntries {
				if h, ok := e.BlobHash.Value(); ok {
					need = append(need, h)
				}
			}
		}
	case *packet.ChangeDimension:
		// The chunks still waited for belong to the dimension left behind.
		c.waiting = nil
		c.qmu.Lock()
		c.asked = nil
		c.qmu.Unlock()
	}
	if len(need) != 0 {
		c.answer(need)
	}
	if len(need) == 0 && (len(c.waiting) == 0 || !changesWorld(pk)) {
		handle(pk)
		return
	}
	c.waiting = append(c.waiting, waitingPacket{pk, need})
	c.release(handle)
}

// changesWorld reports whether pk must keep its place behind a chunk that is still incomplete.
func changesWorld(pk packet.Packet) bool {
	switch pk.(type) {
	case *packet.LevelChunk, *packet.SubChunk, *packet.UpdateBlock, *packet.UpdateBlockSynced,
		*packet.UpdateSubChunkBlocks, *packet.BlockActorData, *packet.BlockEvent, *packet.NetworkChunkPublisherUpdate:
		return true
	}
	return false
}

// answer queues which of the blobs the server named are held and which to send.
func (c *blobCache) answer(need []uint64) {
	c.qmu.Lock()
	defer c.qmu.Unlock()
	for _, h := range need {
		if _, ok := c.blobs[h]; ok {
			if !slices.Contains(c.hit, h) {
				c.hit = append(c.hit, h)
			}
		} else if !c.asked[h] {
			if c.asked == nil {
				c.asked = map[uint64]bool{}
			}
			c.asked[h] = true
			c.miss = append(c.miss, h)
		}
	}
}

func (c *blobCache) keep(h uint64, data []byte) {
	if _, ok := c.blobs[h]; ok {
		return
	}
	if c.blobs == nil {
		c.blobs = map[uint64][]byte{}
	}
	c.qmu.Lock()
	delete(c.asked, h)
	c.qmu.Unlock()
	c.blobs[h] = bytes.Clone(data)
	c.order = append(c.order, h)
	c.size += len(data)
}

// release hands over the waiting packets that are complete, up to the first that is not. Blobs are
// trimmed only when nothing waits: a packet may count on any of them.
func (c *blobCache) release(handle func(packet.Packet)) {
	for len(c.waiting) != 0 {
		w := c.waiting[0]
		for _, h := range w.need {
			if _, ok := c.blobs[h]; !ok {
				return
			}
		}
		c.waiting = c.waiting[1:]
		handle(c.whole(w.pk))
	}
	for c.size > blobCacheBytes && len(c.order) != 0 {
		h := c.order[0]
		c.order = c.order[1:]
		c.size -= len(c.blobs[h])
		delete(c.blobs, h)
	}
}

// whole is pk as a server without the cache would have sent it.
func (c *blobCache) whole(pk packet.Packet) packet.Packet {
	switch pk := pk.(type) {
	case *packet.LevelChunk:
		if !pk.CacheEnabled {
			return pk
		}
		// The blobs are the sub chunks, then the biomes; the border blocks and block entities
		// follow in the packet itself.
		out := *pk
		out.CacheEnabled, out.BlobHashes, out.RawPayload = false, nil, nil
		for _, h := range pk.BlobHashes {
			out.RawPayload = append(out.RawPayload, c.blobs[h]...)
		}
		out.RawPayload = append(out.RawPayload, pk.RawPayload...)
		return &out
	case *packet.SubChunk:
		if !pk.CacheEnabled {
			return pk
		}
		out := *pk
		out.CacheEnabled, out.SubChunkEntries = false, slices.Clone(pk.SubChunkEntries)
		for i := range out.SubChunkEntries {
			e := &out.SubChunkEntries[i]
			h, ok := e.BlobHash.Value()
			if !ok {
				continue
			}
			rest, _ := e.RawPayload.Value()
			e.RawPayload = protocol.Option(slices.Concat(c.blobs[h], rest))
			e.BlobHash = protocol.Optional[uint64]{}
		}
		return &out
	}
	return pk
}
