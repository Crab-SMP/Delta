package service

import (
	"bufio"
	"bytes"
	"testing"
)

func TestReadProxyHeader(t *testing.T) {
	v4 := append([]byte(proxySignature), 0x21, 0x11, 0, 12, 203, 0, 113, 7, 10, 0, 0, 1, 0x1f, 0x90, 0x63, 0xdd)
	br := bufio.NewReader(bytes.NewReader(append(v4, 0x10, 0x00)))
	a, err := readProxyHeader(br)
	if err != nil || a == nil || a.String() != "203.0.113.7:8080" {
		t.Fatalf("got %v, %v", a, err)
	}
	if b, _ := br.Peek(1); b[0] != 0x10 {
		t.Fatalf("the handshake lost its first byte: %x", b)
	}
	if a, err := readProxyHeader(bufio.NewReader(bytes.NewReader([]byte{0x10, 0, 1}))); a != nil || err != nil {
		t.Fatalf("a plain connection: %v, %v", a, err)
	}
	if _, err := readProxyHeader(bufio.NewReader(bytes.NewReader([]byte("\r\n\r\nGET / HTTP/1.1\r\n")))); err == nil {
		t.Fatal("a false header was taken")
	}
}
