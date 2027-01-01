package service

import (
	"bufio"
	"net"
	"net/netip"
	"strings"
	"testing"
)

func TestProxyHeader(t *testing.T) {
	v2 := proxySignature + "\x21\x11\x00\x0c\xcb\x00\x71\x07\x0a\x00\x00\x01\x15\xb3\x63\xdd"
	for _, c := range []struct{ name, in, addr, rest, err string }{
		{"version 1", "PROXY TCP4 203.0.113.7 10.0.0.1 5555 25565\r\n\x10\x00", "203.0.113.7:5555", "\x10\x00", ""},
		{"version 1, unknown", "PROXY UNKNOWN\r\n\x10\x00", "", "\x10\x00", ""},
		{"version 2", v2 + "\x10\x00", "203.0.113.7:5555", "\x10\x00", ""},
		{"no header", "\x10\x00abc", "", "\x10\x00abc", ""},
		{"a handshake of 80 bytes", "P\x00" + strings.Repeat("x", 78), "", "P\x00" + strings.Repeat("x", 78), ""},
		{"nonsense", "PROXY TCP4 here there 1 2\r\n", "", "", "bad"},
	} {
		br := bufio.NewReader(strings.NewReader(c.in))
		a, err := readProxyHeader(br)
		if (err != nil) != (c.err != "") {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		got := ""
		if a != nil {
			got = a.String()
		}
		rest := make([]byte, len(c.rest))
		_, _ = br.Read(rest)
		if got != c.addr || string(rest) != c.rest {
			t.Errorf("%s: %q, then %q", c.name, got, rest)
		}
	}
	proxies := []netip.Prefix{netip.MustParsePrefix("109.176.229.187/32")}
	from := func(ip string) net.Addr { return &net.TCPAddr{IP: net.ParseIP(ip), Port: 1} }
	if !fromProxy(from("109.176.229.187"), proxies) || fromProxy(from("203.0.113.9"), proxies) || isProxy(from("203.0.113.9"), nil) {
		t.Error("who the proxy is")
	}
}
