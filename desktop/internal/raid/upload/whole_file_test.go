package upload

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Resume an actual server-shaped verifying row: all immutable parts already
// exist and are confirmed. No replacement URLs or client progress guesses.
func seedVerifying(t *testing.T, f *rawContractFake, p *Prepared) {
	t.Helper()
	f.manifest = p.Manifest
	f.generation = make([]int, p.Manifest.PartCount)
	f.keys = make([]string, p.Manifest.PartCount)
	for i, path := range p.parts {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f.keys[i] = f.key(i)
		f.objects[f.keys[i]] = data
		f.confirmed = append(f.confirmed, i)
	}
	f.starts = 1 // the earlier upload, before this client's resume
	f.finishVerified = p.Manifest.PartCount
	f.verifying = true
}

func TestWholeFilePendingWaitKeepsDurableJobAndUIUntilComplete(t *testing.T) {
	for _, resume := range []bool{false, true} {
		t.Run(fmt.Sprintf("verifying-start-%t", resume), func(t *testing.T) {
			in, p := twoParts(t)
			// Exceed both the old eight-stall and 63-total-call budgets.
			pendingReplies := MaxParts + 5
			f := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1, wholeFileYields: pendingReplies}
			if resume {
				seedVerifying(t, f, p)
			}
			initialStarts := f.starts
			entered, release := make(chan struct{}), make(chan struct{})
			var held, released sync.Once
			c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				f.mu.Lock()
				hold := r.URL.Path == "/api/raid-logs/upload/finish" && f.finishes == pendingReplies
				f.mu.Unlock()
				if hold {
					held.Do(func() { close(entered) })
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
				f.serve(w, r)
			})
			f.url = server.URL
			c.backoff = time.Microsecond
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			m, err := NewManager(c.dir, preparedTransport{c, p})
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			defer released.Do(func() { close(release) })
			if err = m.Enqueue(in); err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitForHeldFinish(t, f, entered, func() Status { return m.Status() })
			s := m.Status()
			if !s.Busy || s.Pending != 1 || s.Message != "Verifying combat log: 2 of 2 parts (8 bytes). Waiting for whole-file verification." {
				t.Fatalf("pending reported as success or lost: %+v", s)
			}
			data, err := os.ReadFile(filepath.Join(c.dir, "upload-state.json"))
			var state uploadState
			if err != nil || json.Unmarshal(data, &state) != nil || len(state.Jobs) != 1 {
				t.Fatalf("queue not durable: %v", err)
			}
			job := state.Jobs[0]
			if !job.Started || job.Stopped || job.RawDone || job.Failures != 0 || len(state.Abandon) != 0 {
				t.Fatalf("pending consumed failure budget: %+v", job)
			}
			data, err = os.ReadFile(filepath.Join(c.dir, "raw-"+p.Manifest.RawHash+".json"))
			var receipt rawSummary
			if err != nil || json.Unmarshal(data, &receipt) != nil || receipt.Status == "complete" {
				t.Fatalf("pending stored as complete: %+v / %v", receipt, err)
			}
			released.Do(func() { close(release) })
			s = waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			if !strings.Contains(s.Message, "uploaded and confirmed") {
				t.Fatal(s.Message)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			wantParts := p.Manifest.PartCount
			if resume {
				wantParts = 0
			}
			if !f.complete || f.abandons != 0 || f.starts != initialStarts+1 || f.finishes != pendingReplies+1 || len(f.puts) != wantParts || len(f.confirms) != wantParts {
				t.Fatalf("wait restarted confirmed transport: %v", f.calls)
			}
			// Scale the real one-to-thirty-minute schedule, not the retry count.
			for i := 1; i < len(f.finishTimes); i++ {
				want := recoveryDelay(i) / time.Second * c.backoff
				if f.finishTimes[i].Sub(f.finishTimes[i-1]) < want {
					t.Fatalf("poll %d skipped worker backoff %s", i, want)
				}
			}
		})
	}
}

// The next finish must not inherit the old one-hour batch deadline once the
// worker wait is known; request-level HTTP timeouts and owner cancellation stay.
type wholeFileDeadlineRemote struct {
	rawRemote
	calls int
	t     *testing.T
}

func (r *wholeFileDeadlineRemote) finish(ctx context.Context, hash string) (rawSummary, error) {
	r.calls++
	if r.calls > 1 {
		if _, bounded := ctx.Deadline(); bounded {
			r.t.Error("worker wait still has the one-hour finish deadline")
		}
		return rawSummary{RawHash: hash, Status: "complete", Confirmed: []int{0, 1}}, nil
	}
	progress := decodeFinishProgress([]byte(`{"verifiedParts":2,"totalParts":2,"verifiedRawBytes":8,"wholeFile":"pending"}`))
	return rawSummary{}, &Refusal{Status: 503, Code: "try_again", Retry: true, Progress: progress}
}

func TestVerifyingStartRequiresAllConfirmedParts(t *testing.T) {
	_, p := twoParts(t)
	c, f := newRawContract(t)
	f.verifying = true
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	if _, err := (rawWire{c}).start(context.Background(), p.Manifest); err == nil {
		t.Fatal("verifying row admitted with unconfirmed parts")
	}
}

func TestWholeFilePendingReleasesBatchDeadline(t *testing.T) {
	_, p := twoParts(t)
	c, _ := newRawContract(t)
	c.backoff = 0
	r := &wholeFileDeadlineRemote{t: t}
	if _, err := c.finishRaw(context.Background(), p, r, false); err != nil {
		t.Fatal(err)
	}
}

// heldFinishStall bounds the gap between two consecutive finish polls, not the
// whole wait. Every poll persists the durable job (an fsync), so the old fixed
// three-second budget for all MaxParts+5 polls measured host I/O, not the
// worker's retry policy, and failed under parallel load. A worker that gives
// up stops polling, so a stalled poll count still fails, with its own message.
const heldFinishStall = 10 * time.Second

func waitForHeldFinish(t *testing.T, f *rawContractFake, entered <-chan struct{}, status func() Status) {
	t.Helper()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	f.mu.Lock()
	seen := f.finishes
	f.mu.Unlock()
	last := time.Now()
	for {
		select {
		case <-entered:
			return
		case now := <-tick.C:
			f.mu.Lock()
			n := f.finishes
			f.mu.Unlock()
			if n != seen {
				seen, last = n, now
				continue
			}
			if now.Sub(last) > heldFinishStall {
				t.Fatalf("worker wait exhausted before completion: no finish poll for %s after %d polls: %+v", heldFinishStall, seen, status())
			}
		}
	}
}
