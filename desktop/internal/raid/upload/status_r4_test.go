package upload

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A new independent progress writer still owns the line even when recovery
// removes the old Found job. Queue-derived notices only replace owned failures.
func TestStatusR4NewerNoticeAfterRemoval(t *testing.T) {
	f := newSiteTransport(true)
	m, _ := queueOnSite(t, f)
	defer m.Close()
	failure := &Refusal{Status: 403, Code: "blocked"}
	f.set(true, failure)
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == failure.Error() })
	progress := FinishProgress{VerifiedParts: 1, TotalParts: 2}
	m.mu.Lock()
	m.activeID = "synthetic-r4-progress"
	m.mu.Unlock()
	ctx := m.progressContext(context.Background(), "synthetic-r4-progress")
	ctx.Value(finishProgressKey{}).(func(FinishProgress))(progress)
	m.mu.Lock()
	m.activeID = ""
	m.mu.Unlock()
	f.set(false, nil)
	s := recoveryRefresh(t, m, f, time.Now().Add(MeRefreshInterval+time.Second))
	// r7: progress is shown only while its transfer runs; this one ended,
	// so the empty queue's line shows (was: the progress line kept).
	if s.Pending != 0 || s.Message != toggleLinked || s.PackMessage != UploadOnlySiteOffRemoved || strings.Contains(f.seen(), "raw") {
		t.Fatalf("removal left a stale line: %+v calls=%s", s, f.seen())
	}
}

func TestStatusR4QueueNoticeStates(t *testing.T) {
	at := time.Now()
	for _, tc := range []struct {
		name string
		jobs []queued
		want string
	}{
		{"empty", nil, toggleLinked},
		{"queued", []queued{{}}, "Waiting for the combat log to be quiet for five minutes."},
		{"quiet", []queued{{RetryAfter: at.Add(time.Minute)}}, errSourceBusy.Error()},
		{"verification", []queued{{Verifying: true, RetryAfter: at.Add(time.Minute)}}, "Waiting for combat log verification. The local file is kept."},
		{"retry", []queued{{Failures: 1, RetryAfter: at.Add(time.Minute)}}, "Waiting to retry the combat log upload. The local file is kept."},
		{"pack", []queued{{RawDone: true, PackFailures: 1, RetryAfter: at.Add(time.Minute)}}, "Waiting to retry the combat log upload. The local file is kept."},
		{"stopped", []queued{{Stopped: true}}, "This upload has stopped; local files are kept."},
		{"stopped-before-quiet", []queued{{Stopped: true}, {RetryAfter: at.Add(time.Minute)}}, errSourceBusy.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &Manager{state: uploadState{Jobs: tc.jobs}, now: func() time.Time { return at }}
			if got := m.queueNoticeLocked(); got != tc.want {
				t.Fatalf("current state notice=%q want=%q", got, tc.want)
			}
		})
	}
}

func TestStatusR4CurrentQueueRecovery(t *testing.T) {
	for _, found := range []bool{false, true} {
		for _, restart := range []bool{false, true} {
			for _, answer := range []string{"unknown", "off", "on"} {
				name := map[bool]string{false: "scored", true: "found"}[found] + "/" + map[bool]string{false: "session", true: "restart"}[restart] + "/" + answer
				t.Run(name, func(t *testing.T) {
					f := newSiteTransport(true)
					dir := t.TempDir()
					m, err := newManager(dir, f, true)
					if err != nil {
						t.Fatal(err)
					}
					defer func() { m.Close() }()
					if _, err = m.Officer(context.Background()); err != nil {
						t.Fatal(err)
					}
					in := rawInput(t, []byte("synthetic r4 recovery\n"))
					if found {
						_, in = foundInput(t, []byte("synthetic r4 recovery\n"))
					}
					at := time.Now()
					if err = os.Chtimes(in.Path, at, at); err != nil {
						t.Fatal(err)
					}
					m.now = func() time.Time { return at }
					if err = m.Enqueue(in); err != nil {
						t.Fatal(err)
					}
					m.Start()
					waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == errSourceBusy.Error() })
					// Keep the real quiet-wait state pending through multiple refresh windows.
					m.mu.Lock()
					state := m.state
					state.Jobs = append([]queued(nil), state.Jobs...)
					state.Jobs[0].RetryAfter = at.Add(10 * time.Minute)
					err = m.saveLocked(state)
					m.mu.Unlock()
					if err != nil {
						t.Fatal(err)
					}
					before := queuedJobs(t, dir)
					blocked := &Refusal{Status: 403, Code: "blocked"}
					f.set(true, blocked)
					if restart {
						m.Close()
						m, err = newManager(dir, f, true)
						if err != nil {
							t.Fatal(err)
						}
						m.now = func() time.Time { return at }
						m.Start()
						waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == blocked.Error() })
					} else {
						if s := recoveryRefresh(t, m, f, at); s.Message != blocked.Error() {
							t.Fatalf("blocked missing: %+v", s)
						}
					}
					notMember := &Refusal{Status: 403, Code: "not_member"}
					f.set(true, notMember)
					if s := recoveryRefresh(t, m, f, at.Add(MeRefreshInterval+time.Second)); s.Message != notMember.Error() {
						t.Fatalf("latest failure missing: %+v", s)
					}
					switch answer {
					case "unknown":
						f.answer(unknownSite)
					case "off":
						f.set(false, nil)
					case "on":
						f.set(true, nil)
					}
					recovered := at.Add(2*MeRefreshInterval + 2*time.Second)
					s := recoveryRefresh(t, m, f, recovered)
					workerDrained(t, m)
					s = m.Status()
					if found && answer == "off" {
						if s.Pending != 0 || s.Message != toggleLinked || s.PackMessage != UploadOnlySiteOffRemoved || strings.Contains(f.seen(), "raw") {
							t.Fatalf("removed stale notice: %+v calls=%s", s, f.seen())
						}
						s = recoveryRefresh(t, m, f, recovered.Add(MeRefreshInterval+time.Second))
						if s.Message != toggleLinked || s.Pending != 0 {
							t.Fatalf("later refresh resurrected failure: %+v", s)
						}
						return
					}
					want := errSourceBusy.Error()
					if found && answer == "unknown" {
						want = UploadOnlySiteHeld
					}
					if s.Pending != 1 || s.Message != want || strings.Contains(f.seen(), "raw") {
						t.Fatalf("current queue notice: %+v want=%q calls=%s", s, want, f.seen())
					}
					if after := queuedJobs(t, dir); !reflect.DeepEqual(before.Jobs, after.Jobs) {
						t.Fatal("recovery changed pending job/deadline")
					}
					// Restoring site on and toggling cannot bypass the quiet deadline.
					f.set(true, nil)
					recoveryRefresh(t, m, f, recovered.Add(MeRefreshInterval+time.Second))
					if err = m.SetEnabled(false); err != nil {
						t.Fatal(err)
					}
					workerDrained(t, m)
					if err = m.SetEnabled(true); err != nil {
						t.Fatal(err)
					}
					workerDrained(t, m)
					if s = m.Status(); s.Pending != 1 || strings.Contains(f.seen(), "raw") {
						t.Fatalf("early send: %+v calls=%s", s, f.seen())
					}
					past := time.Now().Add(-2 * QuietPeriod)
					if err = os.Chtimes(in.Path, past, past); err != nil {
						t.Fatal(err)
					}
					m.mu.Lock()
					later := before.Jobs[0].RetryAfter.Add(time.Second)
					m.now = func() time.Time { return later }
					m.mu.Unlock()
					m.Wake()
					waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
					m.Wake()
					workerDrained(t, m)
					if strings.Count(f.seen(), "raw") != 1 || strings.Contains(f.seen(), "abandon") {
						t.Fatalf("deadline did not send once: %s", f.seen())
					}
				})
			}
		}
	}
}
