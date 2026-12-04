package upload

import (
	"bytes"
	"context"
	"io"
	"net/http"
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
