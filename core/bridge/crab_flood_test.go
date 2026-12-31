package bridge

import (
	"testing"
	"time"
)

func TestFloodGuard(t *testing.T) {
	var g floodGuard
	now := time.Now()
	for range 60 * 100 { // a minute of play
		if now = now.Add(10 * time.Millisecond); !g.more(now) {
			t.Fatal("a normal client was cut off")
		}
	}
	for range 3000 { // half a minute of lag at once
		if !g.more(now) {
			t.Fatal("a client catching up was cut off")
		}
	}
	n := 0
	for n = 0; n < 100000 && g.more(now); n++ {
	}
	if n > floodBurst {
		t.Errorf("a flood got %d packets through", n)
	}
}
