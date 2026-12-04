package upload

import (
	"context"
	"net"
	"net/http"
	"time"
)

// Deadlines follow actual socket progress, not reads into HTTP's send buffer.
// Refresh both directions: the response reader can already be waiting while a
// large request is still writing. The client retains a separate whole-part cap.
type progressingConn struct {
	net.Conn
	stall time.Duration
}

func (c *progressingConn) progress(n int) {
	if n > 0 {
		_ = c.Conn.SetDeadline(time.Now().Add(c.stall))
	}
}
func (c *progressingConn) Read(p []byte) (int, error) {
	n, e := c.Conn.Read(p)
	c.progress(n)
	return n, e
}
func (c *progressingConn) Write(p []byte) (int, error) {
	n, e := c.Conn.Write(p)
	c.progress(n)
	return n, e
}

func (c *Client) setStorageTimeouts(stall, ceiling time.Duration) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// A dedicated connection per PUT avoids refreshing an idle reused connection
	// before its new request, and keeps the deadline scoped to this upload only.
	transport.DisableKeepAlives = true
	dial := &net.Dialer{Timeout: stall}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial.DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		if err = conn.SetDeadline(time.Now().Add(stall)); err != nil {
			_ = conn.Close()
			return nil, err
		}
		return &progressingConn{Conn: conn, stall: stall}, nil
	}
	c.storage.Transport = transport
	c.storage.Timeout = ceiling
}
