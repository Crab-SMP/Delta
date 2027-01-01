package bridge

import (
	"slices"
	"testing"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func TestBlobCache(t *testing.T) {
	var c blobCache
	var sent, got []packet.Packet
	feed := func(pk packet.Packet) {
		c.feed(pk, func(p packet.Packet) { got = append(got, p) })
	}

	// A chunk with one blob missing waits, and a block change after it keeps its place.
	feed(&packet.LevelChunk{CacheEnabled: true, BlobHashes: []uint64{1, 2}, RawPayload: []byte{0}})
	feed(&packet.UpdateBlock{})
	feed(&packet.Text{}) // not part of the world: passes
	// A second chunk naming the same blobs asks for nothing more; one packet says it all.
	send := func(p packet.Packet) { sent = append(sent, p) }
	c.answer([]uint64{2, 1})
	c.flush(send)
	c.flush(send)
	if len(sent) != 1 {
		t.Fatalf("sent %d status packets", len(sent))
	}
	if st := sent[0].(*packet.ClientCacheBlobStatus); !slices.Equal(st.MissHashes, []uint64{1, 2}) || len(st.HitHashes) != 0 {
		t.Fatalf("status %+v", st)
	}
	if len(got) != 1 {
		t.Fatalf("handled %d packets before the blobs came", len(got))
	}
	feed(&packet.ClientCacheMissResponse{Blobs: []protocol.CacheBlob{{Hash: 2, Payload: []byte("bio")}}})
	if len(got) != 1 {
		t.Fatal("handled with a blob still missing")
	}
	feed(&packet.ClientCacheMissResponse{Blobs: []protocol.CacheBlob{{Hash: 1, Payload: []byte("sub")}}})
	if len(got) != 3 {
		t.Fatalf("handled %d packets", len(got))
	}
	lc := got[1].(*packet.LevelChunk)
	if lc.CacheEnabled || string(lc.RawPayload) != "subbio\x00" {
		t.Fatalf("chunk %+v", lc)
	}
	if _, ok := got[2].(*packet.UpdateBlock); !ok {
		t.Fatalf("then %T", got[2])
	}

	// A held blob is a hit and the packet goes through at once, whole.
	sent, got = nil, nil
	feed(&packet.SubChunk{CacheEnabled: true, SubChunkEntries: []protocol.SubChunkEntry{
		{BlobHash: protocol.Option(uint64(1)), RawPayload: protocol.Option([]byte("be"))}}})
	c.flush(send)
	if st := sent[0].(*packet.ClientCacheBlobStatus); !slices.Equal(st.HitHashes, []uint64{1}) || len(st.MissHashes) != 0 {
		t.Fatalf("status %+v", st)
	}
	sc := got[0].(*packet.SubChunk)
	if data, _ := sc.SubChunkEntries[0].RawPayload.Value(); sc.CacheEnabled || string(data) != "subbe" {
		t.Fatalf("sub chunk %q", data)
	}
}
