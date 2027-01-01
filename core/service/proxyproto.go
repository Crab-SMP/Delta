package service

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// The PROXY protocol, as TCP proxies send it in front of a connection: the player's own address. Version 2 (bytes;
// HAProxy's send-proxy-v2, TCPShield) and version 1 (a line of text; nginx, send-proxy). Option proxy_protocol = "true".
// Option proxy_from (networks, comma separated) names the proxies: every other connection is a player of its own then.
// Without it the port may be reached by nothing but the proxy. A proxy that sends no header works too, its players then
// have no address of their own.

const (
	proxySignature = "\r\n\r\n\x00\r\nQUIT\n"
	proxyLine      = "PROXY "
	longestLine    = 107 // with its line end, as the protocol says
)

var errProxyHeader = errors.New("bad PROXY protocol header")

// readProxyHeader takes the header off br and returns the address in it, nil when there is none.
func readProxyHeader(br *bufio.Reader) (net.Addr, error) {
	b, err := br.Peek(1)
	if err != nil {
		return nil, err
	}
	if b[0] == proxyLine[0] {
		// A handshake of 80 bytes starts with a P as well.
		if b, err := br.Peek(len(proxyLine)); err == nil && string(b) == proxyLine {
			return readProxyLine(br)
		}
		return nil, nil
	}
	if b[0] != proxySignature[0] {
		return nil, nil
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

// readProxyLine reads "PROXY TCP4 <player> <proxy> <port> <port>\r\n" (version 1).
func readProxyLine(br *bufio.Reader) (net.Addr, error) {
	line := make([]byte, 0, longestLine)
	for len(line) < longestLine {
		c, err := br.ReadByte()
		if err != nil {
			return nil, err
		}
		if line = append(line, c); c != '\n' {
			continue
		}
		f := strings.Fields(string(line))
		if len(f) >= 2 && f[1] == "UNKNOWN" {
			return nil, nil
		}
		if len(f) != 6 || f[1] != "TCP4" && f[1] != "TCP6" {
			return nil, errProxyHeader
		}
		ip, err := netip.ParseAddr(f[2])
		port, err2 := strconv.ParseUint(f[4], 10, 16)
		if err != nil || err2 != nil {
			return nil, errProxyHeader
		}
		return &net.TCPAddr{IP: net.IP(ip.AsSlice()), Port: int(port)}, nil
	}
	return nil, errProxyHeader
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
	return len(proxies) == 0 || isProxy(a, proxies)
}

func isProxy(a net.Addr, proxies []netip.Prefix) bool {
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
