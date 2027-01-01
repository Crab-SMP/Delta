package bridge

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// The header orders are from a recording of the game.
func TestGameHTTPHeaderOrder(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	got := make(chan []string, 2)
	go func() {
		for range 2 {
			c, err := l.Accept()
			if err != nil {
				return
			}
			r := bufio.NewReader(c)
			var names []string
			length := 0
			_, _ = r.ReadString('\n')
			for {
				s, err := r.ReadString('\n')
				if err != nil || s == "\r\n" {
					break
				}
				name, value, _ := strings.Cut(strings.TrimSpace(s), ": ")
				names = append(names, name)
				if name == "Content-Length" {
					for _, d := range value {
						length = length*10 + int(d-'0')
					}
				}
			}
			_, _ = io.CopyN(io.Discard, r, int64(length))
			_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok"))
			got <- names
			_ = c.Close()
		}
	}()

	client := &http.Client{Transport: gameHTTP{}}
	for _, c := range []struct {
		method, body string
		want         []string
	}{
		{http.MethodGet, "", []string{"Connection", "User-Agent", "Host"}},
		{http.MethodPost, "v=0", []string{"Connection", "Content-Type", "User-Agent", "Content-Length", "Host"}},
	} {
		req, err := http.NewRequest(c.method, "http://"+l.Addr().String()+"/v1/join", strings.NewReader(c.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("User-Agent", "libhttpclient/1.0.0.0")
		if c.body != "" {
			req.Header.Set("Content-Type", "application/sdp")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if string(b) != "ok" {
			t.Fatalf("body %q", b)
		}
		if names := <-got; !slices.Equal(names, c.want) {
			t.Errorf("%s headers %v, the game sends %v", c.method, names, c.want)
		}
	}
}
