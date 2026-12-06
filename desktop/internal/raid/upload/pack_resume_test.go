package upload

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type packHTTPTransport struct {
	packTransport
	client *Client
}

func (f *packHTTPTransport) UploadPack(ctx context.Context, p PackInput) error {
	f.mu.Lock()
	f.packCalls++
	f.calls = append(f.calls, "pack")
	f.mu.Unlock()
	return f.client.UploadPack(ctx, p)
}

func TestPackQueueLostControlOrPutReplyAcrossRestart(t *testing.T) {
	for _, loseAt := range []string{"start", "put", "finish"} {
		t.Run(loseAt, func(t *testing.T) {
			in := queuedPackInput(t)
			p := in.Nights[0].Packs[0]
			var lock sync.Mutex
			stored := map[int]bool{}
			confirmed := []int{}
			puts := 0
			lost := false
			offline := false
			var base string
			c, s := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				lock.Lock()
				defer lock.Unlock()
				if offline {
					reply(w, 503, map[string]string{"error": "unavailable"})
					return
				}
				stage := "start"
				if strings.Contains(r.URL.Path, "/storage/") {
					stage = "put"
				} else if strings.HasSuffix(r.URL.Path, "/finish") {
					stage = "finish"
				}
				if stage == "put" {
					var i int
					_, _ = fmt.Sscanf(r.URL.Path, "/storage/%d", &i)
					_, _ = io.Copy(io.Discard, r.Body)
					stored[i] = true
					puts++
				}
				if stage == "finish" {
					var control struct {
						Revision string
						Part     int
					}
					_ = json.NewDecoder(r.Body).Decode(&control)
					if control.Revision != strings.Repeat("b", 64) || !stored[control.Part] {
						t.Error("unbound finish")
					}
					if !contains(confirmed, control.Part) {
						confirmed = append(confirmed, control.Part)
					}
				}
				if !lost && stage == loseAt {
					lost = true
					offline = true
					conn, _, _ := w.(http.Hijacker).Hijack()
					_ = conn.Close()
					return
				}
				status := "pending"
				if len(confirmed) == len(p.Parts) {
					status = "complete"
				}
				if stage == "put" {
					reply(w, 200, map[string]any{})
					return
				}
				body := map[string]any{"revision": strings.Repeat("b", 64), "status": status, "confirmed": confirmed}
				if stage == "start" {
					uploads := []any{}
					for i, part := range p.Parts {
						state := "missing"
						if stored[i] {
							state = "uploaded"
						}
						if contains(confirmed, i) {
							state = "confirmed"
						}
						v := map[string]any{"part": i, "path": strings.TrimSuffix(part.Path, ".gz") + "-00000000-0000-4000-8000-000000000001.gz", "bytes": len(part.Gzip), "sha256": nightContentHash(part.Gzip), "state": state}
						if state == "missing" {
							v["signedUrl"] = fmt.Sprintf("%s/storage/%d", base, i)
						}
						uploads = append(uploads, v)
					}
					body["uploads"] = uploads
				}
				reply(w, 200, body)
			})
			base = s.URL
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			transport := &packHTTPTransport{packTransport: packTransport{testTransport: testTransport{linked: true}, officer: true}, client: c}
			dir := t.TempDir()
			m, err := NewManager(dir, transport)
			if err != nil {
				t.Fatal(err)
			}
			if err = m.Enqueue(in); err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool {
				return !s.Busy && s.Pending == 1 && strings.Contains(s.PackMessage, "not uploaded")
			})
			m.Close()
			if transport.seen() != "night,raw,pack" {
				t.Fatal(transport.seen())
			}
			nextClient, err := NewClient(base, c.dir)
			if err != nil {
				t.Fatal(err)
			}
			transport.client = nextClient
			next, err := NewManager(dir, transport)
			if err != nil {
				t.Fatal(err)
			}
			defer next.Close()
			if !next.state.Jobs[0].RawDone || len(next.state.Jobs[0].NightsDone) != 1 || next.state.Jobs[0].RetryAfter.IsZero() {
				t.Fatal("missing durable accepted state")
			}
			due := next.state.Jobs[0].RetryAfter
			next.now = func() time.Time { return due }
			lock.Lock()
			offline = false
			lock.Unlock()
			next.Start()
			waitStatus(t, next, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			if transport.seen() != "night,raw,pack,pack" {
				t.Fatal("repeated independent uploads", transport.seen())
			}
			lock.Lock()
			defer lock.Unlock()
			if !lost || puts != len(p.Parts) || len(confirmed) != len(p.Parts) {
				t.Fatalf("resume rewrote parts or lost confirmation: lost=%v puts=%d confirmed=%v", lost, puts, confirmed)
			}
		})
	}
}
