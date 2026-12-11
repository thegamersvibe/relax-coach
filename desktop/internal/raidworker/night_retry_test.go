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

// farRetry is a saved retry deadline no build of the worker writes: its
// longest wait is one day (failNight's cap, appVersionRecheck).
var farRetry = time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)

// PR #144 review r3, point 3: a saved deadline more than two days ahead (a
// hand-edited failures.json, a clock set back) is due now. Before the bound,
// a night failed with any reason and a 2099 deadline was skipped silently for
// decades. A deadline inside the bound still cools down.
func TestFarRetryDeadlineIsDue(t *testing.T) {
	for _, tc := range []struct {
		name   string
		next   time.Time
		cooled bool
	}{
		{"year_2099", farRetry, false},
		{"just_past_two_days", time.Now().UTC().Add(49 * time.Hour), false},
		{"inside_two_days_cools", time.Now().UTC().Add(47 * time.Hour), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			c := mergeConfig(t, f)
			st, err := openState(c.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			st.failures[f.night] = NightFailure{NightID: f.night, Reason: ErrRetry.Error(), Attempts: 3, NextRetry: tc.next}
			if err = st.saveFailures(); err != nil {
				t.Fatal(err)
			}
			s, err := Run(context.Background(), c, io.Discard)
			if st, err2 := openState(c.StateDir); err2 != nil {
				t.Fatal(err2)
			} else if tc.cooled {
				if err != ErrRetry || s.Merged != 0 || s.Deferred != 1 || f.starts != 0 || !st.failures[f.night].NextRetry.Equal(tc.next) {
					t.Fatalf("a deadline inside two days must still cool down: %+v err=%v starts=%d", s, err, f.starts)
				}
			} else if err != nil || s.Merged != 1 || s.Deferred != 0 || f.starts != 1 || len(st.failures) != 0 {
				t.Fatalf("a far deadline skipped the night: %+v err=%v starts=%d failures=%+v", s, err, f.starts, st.failures)
			}
		})
	}
}

// The same bound on a live journal entry's rebuild: reconciliation honors a
// failed rebuild's backoff, but not a deadline beyond two days. The entry's
// recorded hash differs from the rebuilt output, so the rebuild ends in
// sources_changed and re-marks the night with an ordinary deadline.
func TestFarRetryDeadlineRebuildsPendingEntry(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	hash := strings.Repeat("b", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		var control struct{ Action, RawHash string }
		_ = json.Unmarshal(b, &control)
		if control.Action == "finish" && control.RawHash == hash {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":"parts_pending"}`)
			return
		}
		f.serve(w, r)
	}))
	defer srv.Close()
	c := mergeConfig(t, f)
	c.SiteURL = srv.URL
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	st.pending[hash] = publication{NightID: f.night, Runs: 2}
	st.failures[f.night] = NightFailure{NightID: f.night, Reason: errUploadConflict.Error(), Attempts: 2, NextRetry: farRetry}
	if err = st.save(); err != nil {
		t.Fatal(err)
	}
	if err = st.saveFailures(); err != nil {
		t.Fatal(err)
	}
	s, err := Run(context.Background(), c, io.Discard)
	if st, err = openState(c.StateDir); err != nil {
		t.Fatal(err)
	}
	for _, failure := range s.Failures {
		if failure.NextRetry.Equal(farRetry) {
			t.Fatalf("the 2099 deadline still held the entry back: %+v", s)
		}
	}
	if marker, ok := st.failures[f.night]; !ok || marker.NextRetry.After(time.Now().Add(2*time.Hour)) || marker.Reason != ErrChanged.Error() {
		t.Fatalf("the night was not rebuilt and re-marked: failures=%+v summary=%+v", st.failures, s)
	}
}
