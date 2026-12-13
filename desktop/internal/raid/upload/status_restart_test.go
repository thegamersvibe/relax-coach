package upload

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Persisted jobs survive the manager, but its constructor prompt is not a
// waiting notice. Recovery must use the new answer without changing deadlines.
func TestStatusRestartRecovery(t *testing.T) {
	for _, answer := range []string{"unknown", "off", "on"} {
		for _, future := range []bool{false, true} {
			for _, newer := range []bool{false, true} {
				if newer && answer != "unknown" {
					continue
				}
				name := answer
				if future {
					name += "/future"
				} else {
					name += "/due"
				}
				if newer {
					name += "/newer"
				}
				t.Run(name, func(t *testing.T) {
					f := newSiteTransport(true)
					m, dir := queueOnSite(t, f)
					at := time.Now()
					if future {
						m.mu.Lock()
						state := m.state
						state.Jobs[0].RetryAfter = at.Add(2 * time.Hour)
						err := m.saveLocked(state)
						m.mu.Unlock()
						if err != nil {
							t.Fatal(err)
						}
					}
					before := queuedJobs(t, dir)
					path := before.Jobs[0].Input.Path
					m.Close()
					failure := &Refusal{Status: 403, Code: "blocked"}
					f.set(true, failure)
					f.reset()
					var err error
					m, err = newManager(dir, f, true)
					if err != nil {
						t.Fatal(err)
					}
					defer m.Close()
					m.now = func() time.Time { return at }
					m.retryBase = time.Hour
					m.Start()
					waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == failure.Error() })
					want := UploadOnlySiteHeld
					if newer {
						progress := FinishProgress{VerifiedParts: 1, TotalParts: 2}
						m.mu.Lock()
						m.activeID = "synthetic-restart-progress"
						m.mu.Unlock()
						ctx := m.progressContext(context.Background(), "synthetic-restart-progress")
						ctx.Value(finishProgressKey{}).(func(FinishProgress))(progress)
						m.mu.Lock()
						m.activeID = ""
						m.mu.Unlock()
						// r7: the ended transfer's progress goes; want stays
						// the queue's line (was: the progress line kept).
					}
					switch answer {
					case "unknown":
						f.answer(unknownSite)
					case "off":
						f.set(false, nil)
					case "on":
						f.set(true, nil)
					}
					recoveredAt := at.Add(MeRefreshInterval + time.Second)
					s := recoveryRefresh(t, m, f, recoveredAt)
					if answer == "off" {
						if s.Pending != 0 || s.Message != toggleLinked || s.PackMessage != UploadOnlySiteOffRemoved || strings.Contains(f.seen(), "raw") {
							t.Fatalf("off recovery: %+v calls=%s", s, f.seen())
						}
						if _, err := os.Stat(path); err != nil {
							t.Fatal(err)
						}
						return
					}
					if answer == "unknown" || future {
						if answer == "on" {
							want = errSourceBusy.Error()
						}
						if s.Pending != 1 || s.Message != want || strings.Contains(f.seen(), "raw") {
							t.Fatalf("held recovery: %+v want=%q calls=%s", s, want, f.seen())
						}
						if after := queuedJobs(t, dir); !reflect.DeepEqual(before.Jobs, after.Jobs) {
							t.Fatal("recovery changed persisted job/deadline")
						}
					}
					if answer == "unknown" {
						f.set(true, nil)
						recoveryRefresh(t, m, f, recoveredAt.Add(MeRefreshInterval+time.Second))
					}
					if future {
						workerDrained(t, m)
						if s := m.Status(); s.Pending != 1 || strings.Contains(f.seen(), "raw") {
							t.Fatalf("on bypassed pending deadline: %+v calls=%s", s, f.seen())
						}
						if after := queuedJobs(t, dir); !reflect.DeepEqual(before.Jobs, after.Jobs) {
							t.Fatal("on changed persisted job/deadline")
						}
						m.mu.Lock()
						later := before.Jobs[0].RetryAfter.Add(time.Second)
						m.now = func() time.Time { return later }
						m.mu.Unlock()
						m.Wake()
					}
					s = waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
					m.Wake()
					workerDrained(t, m)
					if strings.Count(f.seen(), "raw") != 1 || strings.Contains(f.seen(), "abandon") || s.Message != UploadOnlyDone {
						t.Fatalf("on failed normal admission: %+v calls=%s", s, f.seen())
					}
				})
			}
		}
	}
}
