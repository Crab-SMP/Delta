package bridge

import (
	"log/slog"
	"sync"
	"time"

	jserver "delta/core/internal/jserver"
	"github.com/ezchr/go-mcjava/latest"
	"github.com/ezchr/go-mcjava/version"
	"github.com/ezchr/go-mcjava/wire"
)

// JavaConn is the Java client's connection in the play state. Packets are queued (never blocking
// the caller, which may hold the player lock) and written by one goroutine in bursts, as
// javasession does. Every packet is written with its newest protocol's (go-mcjava/latest) id; the writer remaps it for the
// client's version.
type JavaConn struct {
	log  *slog.Logger
	conn *wire.Conn
	ver  *version.Version

	// sentTypes is the Java type sent for each entity id (add_entity), for its entity data.
	sentMu    sync.Mutex
	sentTypes map[int32]string

	outMu  sync.Mutex
	out    []outPacket
	urgent bool // what is queued goes out at once
	wake   chan struct{}
	closed chan struct{}
	once   sync.Once

	writers sync.Pool
}

type outPacket struct {
	id int32
	w  *wire.Writer
}

// A burst of packets goes out in one write: the writer waits flushStep at a time until no more come, flushMost times at
// most. Nothing is worth a whole tick's wait here, and a keep-alive, which measures the ping, none at all.
const (
	flushStep = 300 * time.Microsecond
	flushMost = 6
)

// maxQueued is how many packets may wait before a client that stopped reading is dropped.
const maxQueued = 1 << 16

func newJavaConn(jp *jserver.Player, log *slog.Logger) *JavaConn {
	c := &JavaConn{log: log, conn: jp.Conn, ver: jp.Version, wake: make(chan struct{}, 1), closed: make(chan struct{})}
	if c.ver == nil {
		c.ver = version.Newest
	}
	c.writers.New = func() any { return &wire.Writer{B: make([]byte, 0, 256)} }
	go c.writeLoop()
	return c
}

// Packet returns a writer for a packet body; pass it to Queue.
func (c *JavaConn) Packet() *wire.Writer {
	w := c.writers.Get().(*wire.Writer)
	w.Reset()
	return w
}

// Queue sends a packet built with Packet (id is the newest protocol's, from go-mcjava/latest).
func (c *JavaConn) Queue(id int32, w *wire.Writer) {
	select {
	case <-c.closed:
		return
	default:
	}
	c.outMu.Lock()
	c.out = append(c.out, outPacket{id, w})
	c.urgent = c.urgent || id == latest.ClientboundPlayKeepAlive
	n := len(c.out)
	c.outMu.Unlock()
	if n > maxQueued {
		c.log.Info("java send queue full", "packets", n)
		c.Close()
		return
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Closed is closed once the connection is closing.
func (c *JavaConn) Closed() <-chan struct{} { return c.closed }

// Close closes the connection after writing what is queued (at most a second).
func (c *JavaConn) Close() {
	c.once.Do(func() {
		_ = c.conn.NetConn().SetWriteDeadline(time.Now().Add(time.Second))
		close(c.closed)
	})
}

// gather waits until a burst is over.
func (c *JavaConn) gather() {
	had := -1
	for range flushMost {
		c.outMu.Lock()
		n, urgent := len(c.out), c.urgent
		c.urgent = false
		c.outMu.Unlock()
		if urgent || n == had {
			return
		}
		had = n
		time.Sleep(flushStep)
	}
}

func (c *JavaConn) writeLoop() {
	defer c.conn.Close()
	var batch []outPacket
	for {
		closing := false
		select {
		case <-c.wake:
			c.gather()
		case <-c.closed:
			closing = true
		}
		c.outMu.Lock()
		batch, c.out = c.out, batch[:0]
		c.outMu.Unlock()
		for _, p := range batch {
			var err error
			if id := c.ver.ClientboundPlay(p.id); id >= 0 { // -1: the client's version has no such packet
				err = c.conn.WritePacket(id, p.w.B)
			}
			if cap(p.w.B) <= 1<<16 {
				c.writers.Put(p.w)
			}
			if err != nil {
				c.Close()
				return
			}
		}
		if err := c.conn.Flush(); err != nil || closing {
			c.Close()
			return
		}
	}
}

// javaPacket is one packet read from the client, with its newest-protocol id (-1: a packet of an older
// version that 26.3 does not have; legacyID is then its own id).
type javaPacket struct {
	id, legacyID int32
	body         []byte
	err          error
	at           time.Time // when it came
}

// readLoop reads the client's packets into ch until the connection fails.
func (c *JavaConn) readLoop(ch chan<- javaPacket, done <-chan struct{}) {
	var flood floodGuard
	for {
		id, body, err := c.conn.ReadPacket()
		if err == nil && !flood.more(time.Now()) {
			err = errFlood
		}
		pk := javaPacket{id: -1, legacyID: id, err: err, at: time.Now()}
		if err == nil {
			pk.id = c.ver.ServerboundPlay(id)
			pk.body = append([]byte(nil), body...) // the connection reuses its read buffer
		}
		select {
		case ch <- pk:
		case <-done:
			return
		}
		if err != nil {
			return
		}
	}
}

// Disconnect sends a disconnect reason and closes the connection.
func (c *JavaConn) Disconnect(reason string) {
	w := c.Packet()
	writeText(w, reason)
	c.Queue(latest.ClientboundPlayDisconnect, w)
	c.Close()
}
