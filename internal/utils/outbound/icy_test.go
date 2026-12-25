package outbound

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"testing"
)

// answerRaw is a server that answers every request with the bytes of answer and closes the connection.
func answerRaw(t *testing.T, answer string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			if _, err := http.ReadRequest(bufio.NewReader(conn)); err == nil {
				io.WriteString(conn, answer)
			}
			conn.Close()
		}
	}()
	return "http://" + ln.Addr().String() + "/"
}

func TestShoutcastAnswer(t *testing.T) {
	const rest = " 200 OK\r\nicy-name: Old Radio\r\nContent-Type: audio/mpeg\r\n\r\nICY audio"
	for _, protocol := range []string{"ICY", "HTTP/1.0"} {
		resp, err := Fetch(context.Background(), NewClient(true), http.MethodGet, answerRaw(t, protocol+rest), nil)
		if err != nil {
			t.Errorf("%s: %v", protocol, err)
			continue
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || string(body) != "ICY audio" || resp.Header.Get("Icy-Name") != "Old Radio" {
			t.Errorf("%s: %s, headers %v, body %q, %v", protocol, resp.Status, resp.Header, body, err)
		}
	}
	// an answer that is no HTTP, shorter than the bytes looked at, or empty is an error
	for _, answer := range []string{"ICE 200 OK\r\n\r\n", "IC", ""} {
		if resp, err := Fetch(context.Background(), NewClient(true), http.MethodGet, answerRaw(t, answer), nil); err == nil {
			resp.Body.Close()
			t.Errorf("the answer %q is accepted", answer)
		}
	}
}
