package service

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"
)

// PROXY protocol v2, as TCPShield and other TCP proxies send it in front of a connection: the player's
// own address. Option proxy_protocol = "true"; only for a port that nothing but the proxy can reach.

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
