package upload

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"sync/atomic"
	"testing"
	"time"
)

func TestStorageStalledConnectionTimesOut(t *testing.T) {
	release := make(chan struct{})
	c, s := testClient(t, func(w http.ResponseWriter, r *http.Request) { <-release })
	t.Cleanup(func() { close(release) })
	if scaled, ok := any(c).(interface {
		setStorageTimeouts(time.Duration, time.Duration)
	}); ok {
		scaled.setStorageTimeouts(100*time.Millisecond, 2*time.Second)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	err := c.put(ctx, s.URL+"/storage/stalled", bytes.NewReader(make([]byte, PartMaxBytes)), PartMaxBytes)
	if ctx.Err() != nil || !retryable(err) || time.Since(start) >= time.Second {
		t.Fatalf("stall was not bounded: %v (%v)", err, time.Since(start))
	}
}

func TestStorageSlowProgressCompletes(t *testing.T) {
	// Scale time by 64: 40 MiB at 160 KiB/s takes 256s in production;
	// 40 MiB at 10 MiB/s takes 4s here. The old scaled 90s cap expires.
	size := int64(PartMaxBytes)
	c, s := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 128*1024)
		var got int64
		for got < size {
			n, err := io.ReadFull(r.Body, buf)
			got += int64(n)
			if err != nil {
				return
			}
			time.Sleep(12500 * time.Microsecond)
		}
		reply(w, 200, map[string]any{})
	})
	c.setStorageTimeouts(60*time.Second/64, c.storage.Timeout/64)
	if err := c.put(context.Background(), s.URL+"/storage/slow", bytes.NewReader(make([]byte, size)), size); err != nil {
		t.Fatal("progressing PUT failed:", err)
	}
}

func TestStoragePostWriteDrainCompletes(t *testing.T) {
	for _, secure := range []bool{false, true} {
		name := "http"
		if secure {
			name = "https"
		}
		t.Run(name, func(t *testing.T) {
			const stall = 100 * time.Millisecond
			const size = 32 * 1024 // Fits in the socket even before the server reads.
			written := make(chan error, 1)
			var received atomic.Int64
			s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case err := <-written:
					if err != nil {
						t.Error("request write:", err)
						return
					}
				case <-r.Context().Done():
					return
				}
				// Only start draining after the final socket write. Each read
				// advances, but the total drain exceeds the write-stall budget.
				buf := make([]byte, size/8)
				for received.Load() < size {
					n, err := io.ReadFull(r.Body, buf)
					received.Add(int64(n))
					if err != nil {
						return
					}
					time.Sleep(stall / 2)
				}
				reply(w, http.StatusOK, map[string]any{})
			}))
			if secure {
				s.StartTLS()
			} else {
				s.Start()
			}
			t.Cleanup(s.Close)
			c, err := NewClient(s.URL, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			c.setStorageTimeouts(stall, 4*time.Second)
			if secure {
				roots := x509.NewCertPool()
				roots.AddCert(s.Certificate())
				c.storage.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: roots}
			}
			ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
				WroteRequest: func(info httptrace.WroteRequestInfo) { written <- info.Err },
			})
			if err := c.put(ctx, s.URL+"/storage/drain", bytes.NewReader(make([]byte, size)), size); err != nil {
				t.Fatal("post-write drain failed:", err)
			}
			if received.Load() != size {
				t.Fatalf("received %d bytes; want %d", received.Load(), size)
			}
		})
	}
}

func TestStorageResponseWaitKeepsCeiling(t *testing.T) {
	release := make(chan struct{})
	c, s := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		// Response progress must not re-arm the write-stall deadline either.
		w.Header().Set("Content-Length", "3")
		_, _ = io.WriteString(w, "{")
		w.(http.Flusher).Flush()
		<-release
	})
	t.Cleanup(func() { close(release) })
	const ceiling = 400 * time.Millisecond
	c.setStorageTimeouts(100*time.Millisecond, ceiling)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := time.Now()
	err := c.put(ctx, s.URL+"/storage/ceiling", bytes.NewReader([]byte("body")), 4)
	if ctx.Err() != nil || !retryable(err) || time.Since(start) < ceiling {
		t.Fatalf("response wait did not use its ceiling: %v (%v)", err, time.Since(start))
	}
}

func TestStorageResponseWaitCanBeCancelled(t *testing.T) {
	release := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, s := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		cancel()
		<-release
	})
	t.Cleanup(func() { close(release) })
	c.setStorageTimeouts(100*time.Millisecond, 4*time.Second)
	err := c.put(ctx, s.URL+"/storage/cancel", bytes.NewReader([]byte("body")), 4)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("response wait ignored cancellation: %v", err)
	}
}
