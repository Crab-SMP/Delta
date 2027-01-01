package bridge

import (
	"context"
	"errors"
	"maps"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ezchr/delta/bedrockpack/javapack"

	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// A server whose packs are still being converted has the player spawned already and talks. Its
// packets are read meanwhile and kept for the read loop, so that the conversion knows the texts the
// pack's HUD will show and is right the first time.

// readAheadMax is the most packets kept: past it they wait in the connection as before.
const readAheadMax = 200_000

type readAhead struct {
	mu      sync.Mutex
	texts   map[string]string // the last HUD text of each kind
	pks     []packet.Packet
	stopped atomic.Bool
	done    chan struct{}
}

// The chunk cache is answered here too, as the game answers at once: a server that waits half a
// minute for it does not go on sending chunks. cache is the read loop's, used before it starts.
func startReadAhead(conn *minecraft.Conn, cache *blobCache) *readAhead {
	a := &readAhead{texts: map[string]string{}, done: make(chan struct{})}
	goSafe("read ahead", func() {
		defer close(a.done)
		defer func() { _ = conn.SetReadDeadline(time.Time{}) }()
		for !a.stopped.Load() && len(a.pks) < readAheadMax {
			// A deadline that passes loses nothing: it only lets the loop look at stopped.
			_ = conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
			pk, err := conn.ReadPacket()
			if errors.Is(err, context.DeadlineExceeded) {
				continue
			}
			if err != nil {
				return // the read loop meets it again
			}
			if l, ok := pk.(*packet.NetworkStackLatency); ok {
				// The game answers at once, also while it loads.
				answerLatency(l, func(pk packet.Packet) { _ = conn.WritePacket(pk) })
				continue
			}
			cache.feed(pk, func(pk packet.Packet) { _ = conn.WritePacket(pk) }, a.keep)
		}
	}, nil)
	return a
}

func (a *readAhead) keep(pk packet.Packet) {
	a.pks = append(a.pks, pk)
	kind, t := "", ""
	switch pk := pk.(type) {
	case *packet.SetTitle:
		t = pk.Text
		switch pk.ActionType {
		case packet.TitleActionSetTitle:
			kind = javapack.HudTitle
		case packet.TitleActionSetActionBar:
			kind = javapack.HudActionbar
		case packet.TitleActionTitleTextObject:
			kind, t = javapack.HudTitle, rawText(t)
		case packet.TitleActionActionbarTextObject:
			kind, t = javapack.HudActionbar, rawText(t)
		}
	case *packet.Text:
		if pk.TextType == packet.TextTypeTip {
			kind, t = javapack.HudTip, textMessage(pk)
		}
	}
	if kind != "" && t != "" {
		a.mu.Lock()
		a.texts[kind] = t
		a.mu.Unlock()
	}
}

// hudTexts are the HUD texts read so far.
func (a *readAhead) hudTexts() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return maps.Clone(a.texts)
}

// stop ends the reading and gives the packets read, in order.
func (a *readAhead) stop() []packet.Packet {
	a.stopped.Store(true)
	<-a.done
	return a.pks
}
