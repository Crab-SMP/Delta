package service

import (
	"net"
	"testing"
)

func TestFromProxy(t *testing.T) {
	nets, err := proxyNetworks("198.51.100.0/24, 203.0.113.4/31")
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]bool{"198.51.100.9": true, "203.0.113.5": true, "203.0.113.6": false, "192.0.2.1": false, "::ffff:198.51.100.9": true} {
		if got := fromProxy(&net.TCPAddr{IP: net.ParseIP(ip)}, nets); got != want {
			t.Errorf("%s: %v", ip, got)
		}
	}
	if !fromProxy(&net.TCPAddr{IP: net.ParseIP("192.0.2.1")}, nil) {
		t.Error("no list: every address is the proxy")
	}
	if _, err := proxyNetworks("nonsense"); err == nil {
		t.Error("a bad network is accepted")
	}
}
