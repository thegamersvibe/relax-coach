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
	"time"
)

func TestLiveFailedPublicationBackoffDoesNotBlockHealthyNight(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	hash, bad := strings.Repeat("b", 64), strings.Repeat("0", 63)+"1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		var control struct{ Action, RawHash string }
		json.Unmarshal(b, &control)
		if control.Action == "finish" && control.RawHash == hash {
			w.WriteHeader(409)
			io.WriteString(w, `{"error":"parts_pending"}`)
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
	st.pending[hash] = publication{NightID: bad, Engine: Version, Config: builtInConfig} // this build's own entry
	if err = st.save(); err != nil {
		t.Fatal(err)
	}
	_, err = Run(context.Background(), c, io.Discard)
	if err != ErrMembership {
		t.Fatalf("fixture did not fail recovery: %v", err)
	}
	s, err := Run(context.Background(), c, io.Discard)
	if err != ErrRetry || s.Merged != 1 || f.finishes != 1 {
		t.Fatalf("repeated live failure blocked healthy night: %+v %v", s, err)
	}
	st, err = openState(c.StateDir)
	if err != nil || st.failures[bad].Attempts != 1 || len(st.pending) != 1 {
		t.Fatalf("cooldown not honored: %+v %v", st, err)
	}
}

func TestFailedNightContinuesAndPersistsBackoff(t *testing.T) {
	for _, maxJobs := range []int{1, 2} {
		t.Run(fmt.Sprint(maxJobs), func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			bad := strings.Repeat("0", 63) + "1"
			var badCalls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == workerBase+"waiting" {
					f.mu.Lock()
					ready := f.ready
					f.mu.Unlock()
					nights := []string{bad}
					if ready {
						nights = append(nights, f.night)
					}
					json.NewEncoder(w).Encode(map[string]any{"nights": nights, "next": nil})
					return
				}
				if r.URL.Path == workerBase+"originals" {
					b, _ := io.ReadAll(r.Body)
					r.Body = io.NopCloser(bytes.NewReader(b))
					var control struct{ NightID string }
					json.Unmarshal(b, &control)
					if control.NightID == bad {
						badCalls.Add(1)
					}
				}
				f.serve(w, r)
			}))
			defer srv.Close()
			c := mergeConfig(t, f)
			c.SiteURL, c.MaxJobs = srv.URL, maxJobs
			before := time.Now()
			var out bytes.Buffer
			s, err := Run(context.Background(), c, &out)
			if err != ErrMembership || s.Merged != maxJobs-1 || s.Dropped != 2 {
				t.Fatalf("bad night blocked successor: %+v %v", s, err)
			}
			type failure struct {
				NightID, Reason string
				Attempts        int
				NextRetry       time.Time
				DroppedHashes   []string
			}
			var report struct{ Failures []failure }
			json.Unmarshal(out.Bytes(), &report)
			if len(report.Failures) != 1 || report.Failures[0].NightID != bad || report.Failures[0].Reason != ErrMembership.Error() || report.Failures[0].Attempts != 1 || report.Failures[0].NextRetry.Before(before.Add(time.Minute)) || len(report.Failures[0].DroppedHashes) != 2 {
				t.Fatalf("missing failure/drop/backoff report: %s", out.String())
			}
			calls := badCalls.Load()
			s, err = Run(context.Background(), c, io.Discard)
			if err != ErrRetry || badCalls.Load() != calls || f.finishes != 1 {
				t.Fatalf("reopened cooldown blocked ready work or retried bad night: %+v %v calls=%d/%d finishes=%d", s, err, badCalls.Load(), calls, f.finishes)
			}
			// Make only this synthetic retry due; no sleep or global test clock.
			path := filepath.Join(c.StateDir, "failures.json")
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var stored map[string]failure
			if json.Unmarshal(b, &stored) != nil || len(stored) != 1 || stored[bad].Attempts != 1 {
				t.Fatal("failure not durable")
			}
			record := stored[bad]
			record.NextRetry = time.Now().Add(-time.Second)
			stored[bad] = record
			b, _ = json.Marshal(stored)
			if err := os.WriteFile(path, b, 0600); err != nil {
				t.Fatal(err)
			}
			before = time.Now()
			out.Reset()
			_, err = Run(context.Background(), c, &out)
			if err != ErrMembership || badCalls.Load() <= calls {
				t.Fatalf("due retry never ran: %v", err)
			}
			report.Failures = nil
			json.Unmarshal(out.Bytes(), &report)
			if len(report.Failures) != 1 || report.Failures[0].Attempts != 2 || report.Failures[0].NextRetry.Before(before.Add(2*time.Minute)) {
				t.Fatalf("backoff did not grow: %s", out.String())
			}
		})
	}
}
