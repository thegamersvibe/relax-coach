package upload

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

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
