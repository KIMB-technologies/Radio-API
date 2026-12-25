package outbound

import (
	"io"
	"net"
)

// icyConn is a connection to a server that may be an old Shoutcast server. Those answer with the status line
// "ICY 200 OK", which net/http refuses. icyConn replaces the "ICY" at the start of the first answer with "HTTP/1.0".
// The connection is closed after such an answer, since HTTP/1.0 does not keep it.
type icyConn struct {
	net.Conn
	started bool
	head    []byte // read from Conn already, not returned yet
}

// Read implements io.Reader.
func (c *icyConn) Read(p []byte) (int, error) {
	if !c.started && len(p) > 0 {
		head := make([]byte, 4) // any answer is longer, also the first record of TLS
		n, err := io.ReadFull(c.Conn, head)
		if n == 0 {
			return 0, err // nothing was read, so the next Read starts again
		}
		c.started = true
		c.head = head[:n] // an error comes again with the next Read
		if string(c.head) == "ICY " {
			c.head = []byte("HTTP/1.0 ")
		}
	}
	if len(c.head) > 0 {
		n := copy(p, c.head)
		c.head = c.head[n:]
		return n, nil
	}
	return c.Conn.Read(p)
}
