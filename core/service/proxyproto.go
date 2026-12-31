package service

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
)

// PROXY protocol v2, as TCPShield and other TCP proxies send it in front of a connection: the player's
// own address. Option proxy_protocol = "true". Option proxy_from (networks, comma separated) names the proxies: every
// other connection is a player of its own then. Without it the port may be reached by nothing but the proxy.

const proxySignature = "\r\n\r\n\x00\r\nQUIT\n"

var errProxyHeader = errors.New("bad PROXY protocol header")

// readProxyHeader takes the header off br and returns the address in it, nil when there is none.
func readProxyHeader(br *bufio.Reader) (net.Addr, error) {
	if b, err := br.Peek(1); err != nil || b[0] != proxySignature[0] {
		return nil, err
	}
	if b, err := br.Peek(len(proxySignature)); err != nil || string(b) != proxySignature {
		return nil, errProxyHeader
	}
	var head [16]byte
	if _, err := io.ReadFull(br, head[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(head[14:]))
	if head[12]>>4 != 2 || n > 2048 {
		return nil, errProxyHeader
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(br, body); err != nil {
		return nil, err
	}
	if head[12]&15 != 1 {
		return nil, nil // the proxy's own check, not a player
	}
	switch {
	case head[13]>>4 == 1 && n >= 12:
		return &net.TCPAddr{IP: net.IP(body[:4]), Port: int(binary.BigEndian.Uint16(body[8:]))}, nil
	case head[13]>>4 == 2 && n >= 36:
		return &net.TCPAddr{IP: net.IP(body[:16]), Port: int(binary.BigEndian.Uint16(body[32:]))}, nil
	}
	return nil, nil
}

// proxyNetworks reads option proxy_from.
func proxyNetworks(list string) (out []netip.Prefix, err error) {
	for _, s := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' }) {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return nil, err
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// fromProxy reports whether a connection may name another address as the player's.
func fromProxy(a net.Addr, proxies []netip.Prefix) bool {
	if len(proxies) == 0 {
		return true
	}
	t, ok := a.(*net.TCPAddr)
	if !ok {
		return false
	}
	ip, _ := netip.AddrFromSlice(t.IP)
	for _, p := range proxies {
		if p.Contains(ip.Unmap()) {
			return true
		}
	}
	return false
}
