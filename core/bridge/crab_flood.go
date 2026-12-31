package bridge

import (
	"errors"
	"time"
)

// A client that sends far more than the game ever does is cut off before it costs the server time. A normal one
// sends 40 to 100 packets a second; one that catches up after a lag spike sends some seconds of them at once.
const (
	floodRate  = 500  // packets a second for good
	floodBurst = 6000 // and at once
)

var errFlood = errors.New("too many packets")

type floodGuard struct {
	left float64
	at   time.Time
}

// more takes one packet in and reports whether it is still within bounds.
func (g *floodGuard) more(now time.Time) bool {
	if g.at.IsZero() {
		g.left = floodBurst
	} else {
		g.left = min(floodBurst, g.left+now.Sub(g.at).Seconds()*floodRate)
	}
	g.at = now
	g.left--
	return g.left >= 0
}
