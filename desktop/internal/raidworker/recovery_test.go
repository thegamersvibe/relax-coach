package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// A lost start reply must retain enough durable identity to resume even when
// waiting stops offering the night. A lost finish reply needs no sources at all.
func TestJournalSurvivesLostRepliesOutsideWaiting(t *testing.T) {
	for _, step := range []string{"start", "put", "confirm_raw", "finish"} {
		t.Run(step, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			f.failAt = step
			var hideWaiting atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if hideWaiting.Load() && r.URL.Path == workerBase+"waiting" {
					io.WriteString(w, `{"nights":[],"next":null}`)
					return
				}
				f.serve(w, r)
			}))
			defer srv.Close()
			c := mergeConfig(t, f)
			c.SiteURL, c.MaxJobs = srv.URL, 1
			_, err := Run(context.Background(), c, io.Discard)
			if err == nil || !f.failed || !f.started {
				t.Fatalf("failure did not reach allocation: %v", err)
			}
			st, err := openState(c.StateDir)
			if err != nil || len(st.pending) != 1 {
				t.Fatalf("allocation not durable: %+v %v", st, err)
			}
			hideWaiting.Store(true)
			s, err := Run(context.Background(), c, io.Discard)
			if err != nil || s.Merged != 1 || f.finishes != 1 || f.starts != 1 || f.puts != 3 {
				t.Fatalf("one-job recovery failed: %+v %v starts=%d finishes=%d puts=%d", s, err, f.starts, f.finishes, f.puts)
			}
			st, err = openState(c.StateDir)
			if err != nil || len(st.pending) != 0 {
				t.Fatalf("settled entry retained: %+v %v", st, err)
			}
		})
	}
}

func TestJournalAgesAmbiguousEntriesWithoutStarvingWork(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	hash := strings.Repeat("a", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		var control struct {
			Action  string
			RawHash string
		}
		json.Unmarshal(b, &control)
		if control.RawHash == hash {
			w.WriteHeader(503)
			io.WriteString(w, `{"error":"try_again"}`)
			return
		}
		f.serve(w, r)
	}))
	defer srv.Close()
	c := mergeConfig(t, f)
	c.SiteURL, c.MaxJobs = srv.URL, 1
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	st.pending[hash] = publication{}
	if err = st.save(); err != nil {
		t.Fatal(err)
	}
	for run := 1; run <= 4; run++ {
		var out bytes.Buffer
		s, err := Run(context.Background(), c, &out)
		if err != ErrRetry || (run == 1 && s.Merged != 1) {
			t.Fatalf("run %d: %+v %v", run, s, err)
		}
		var report struct {
			Pending []struct {
				RawHash string
				Runs    int
				Overdue bool
			}
		}
		if json.Unmarshal(out.Bytes(), &report) != nil || len(report.Pending) != 1 || report.Pending[0].RawHash != hash || report.Pending[0].Runs != run || report.Pending[0].Overdue != (run >= 3) {
			t.Fatalf("unresolved entry not aged/reported on run %d: %s", run, out.String())
		}
	}
	if f.finishes != 1 {
		t.Fatal("ambiguous entry blocked healthy work")
	}
}

func TestJournalClearsRefusedChangedStart(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	f.reviseBaseline = true
	c := mergeConfig(t, f)
	_, err := Run(context.Background(), c, io.Discard)
	if err != ErrChanged || f.starts != 0 {
		t.Fatalf("fixture: %v starts=%d", err, f.starts)
	}
	st, err := openState(c.StateDir)
	if err != nil || len(st.pending) != 0 {
		t.Fatalf("refused start retained: %+v %v", st, err)
	}
	f.ready = false
	if _, err = Run(context.Background(), c, io.Discard); err != nil {
		t.Fatal(err)
	}
}

// Upgrade the pre-r1 boolean journal, including entries from refused starts.
// Unknown/terminal allocations must not take the only available job slot.
func TestJournalReconcilesOrphansWithoutSpendingJobs(t *testing.T) {
	for _, n := range []int{1, 20} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reply := httptest.NewRecorder()
				f.serve(reply, r)
				if reply.Code == http.StatusNotFound {
					w.WriteHeader(http.StatusNotFound)
					io.WriteString(w, `{"error":"not_found"}`)
					return
				}
				w.WriteHeader(reply.Code)
				w.Write(reply.Body.Bytes())
			}))
			defer srv.Close()
			c := mergeConfig(t, f)
			c.SiteURL, c.MaxJobs = srv.URL, 1
			if err := os.MkdirAll(c.StateDir, 0700); err != nil {
				t.Fatal(err)
			}
			old := map[string]bool{}
			for i := 1; i <= n; i++ {
				old[fmt.Sprintf("%064x", i)] = true
			}
			b, _ := json.Marshal(old)
			if err := os.WriteFile(filepath.Join(c.StateDir, "pending.json"), b, 0600); err != nil {
				t.Fatal(err)
			}
			s, err := Run(context.Background(), c, io.Discard)
			if err != nil || s.Merged != 1 || f.starts != 1 || f.finishes != 1 {
				t.Fatalf("orphans blocked healthy work: %+v %v starts=%d finishes=%d", s, err, f.starts, f.finishes)
			}
			st, err := openState(c.StateDir)
			if err != nil || len(st.pending) != 0 {
				t.Fatalf("orphan retained: %+v %v", st, err)
			}
			if _, err := Run(context.Background(), c, io.Discard); err != nil {
				t.Fatal(err)
			}
		})
	}
}
