package upload

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync"
	"time"
)

// While writing, refresh both directions: the response reader can already be
// waiting while a large request is still writing. A completed socket write only
// means bytes were accepted locally, not that the peer has drained them.
type progressingConn struct {
	net.Conn
	stall   time.Duration
	mu      sync.Mutex
	written bool
}

func (c *progressingConn) progress(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n > 0 && !c.written {
		_ = c.Conn.SetDeadline(time.Now().Add(c.stall))
	}
}

func (c *progressingConn) requestWritten() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.written = true
	// Buffered bytes may still be draining with no further client I/O. The
	// HTTP client's whole-part ceiling and caller cancellation remain active.
	_ = c.Conn.SetDeadline(time.Time{})
}

func storageRequestContext(ctx context.Context) context.Context {
	var conn *progressingConn
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			raw := info.Conn
			if secure, ok := raw.(*tls.Conn); ok {
				raw = secure.NetConn()
			}
			conn, _ = raw.(*progressingConn)
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil && conn != nil {
				conn.requestWritten()
			}
		},
	})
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
