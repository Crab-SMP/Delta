package bridge

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"time"
)

// gameHTTP writes requests as the game's HTTP library does, in the header order it was recorded
// with: Connection, Content-Type, User-Agent, Content-Length, Host. Go's own client puts Host
// first and sorts the rest, which a server can read. As the game, it takes a connection for each
// request.
type gameHTTP struct{}

// RoundTrip implements [http.RoundTripper].
func (gameHTTP) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		b, err := io.ReadAll(r.Body)
		_ = r.Body.Close()
		if err != nil {
			return nil, err
		}
		body = b
	}
	addr := r.URL.Host
	if r.URL.Port() == "" {
		port := "80"
		if r.URL.Scheme == "https" {
			port = "443"
		}
		addr = net.JoinHostPort(r.URL.Hostname(), port)
	}
	var conn net.Conn
	var err error
	if r.URL.Scheme == "https" {
		conn, err = dialWindowsTLS(r.Context(), "tcp", addr)
	} else {
		conn, err = (&net.Dialer{Timeout: 5 * time.Second}).DialContext(r.Context(), "tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(r.Context(), func() { _ = conn.Close() })
	closeConn := func() error { stop(); return conn.Close() }

	host := r.Host
	if host == "" {
		host = r.URL.Host
	}
	var w bytes.Buffer
	fmt.Fprintf(&w, "%s %s HTTP/1.1\r\nConnection: Keep-Alive\r\n", r.Method, r.URL.RequestURI())
	line := func(name string) {
		for _, v := range r.Header.Values(name) {
			fmt.Fprintf(&w, "%s: %s\r\n", name, v)
		}
	}
	line("Content-Type")
	for _, name := range slices.Sorted(maps.Keys(r.Header)) {
		if name != "Connection" && name != "Content-Type" && name != "User-Agent" {
			line(name)
		}
	}
	line("User-Agent")
	if len(body) > 0 {
		fmt.Fprintf(&w, "Content-Length: %d\r\n", len(body))
	}
	fmt.Fprintf(&w, "Host: %s\r\n\r\n", host)
	w.Write(body)

	if _, err := conn.Write(w.Bytes()); err != nil {
		_ = closeConn()
		return nil, err
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), r)
	if err != nil {
		_ = closeConn()
		return nil, err
	}
	resp.Body = &connBody{ReadCloser: resp.Body, close: closeConn}
	return resp, nil
}

// connBody closes a request's connection with its response body.
type connBody struct {
	io.ReadCloser
	close func() error
}

func (b *connBody) Close() error {
	_ = b.ReadCloser.Close()
	return b.close()
}
