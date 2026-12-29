package upload

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// growTransport records which bytes the raw upload names and which nights went out.
type growTransport struct {
	testTransport
	raws, nights []string
	rawErr       error
}

func (f *growTransport) UploadNight(ctx context.Context, n NightFile) (NightResult, error) {
	f.mu.Lock()
	f.nights = append(f.nights, nightIdentity(n)[:1])
	f.mu.Unlock()
	return f.testTransport.UploadNight(ctx, n)
}
func (f *growTransport) UploadRaw(ctx context.Context, in RawInput) error {
	_, source, _, err := inputMetadata(in)
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.raws = append(f.raws, source.SHA256)
	err = f.rawErr
	f.mu.Unlock()
	return err
}

// scoredAt is a score of b, the log now at path, with one night per id letter.
func scoredAt(path string, b []byte, ids ...string) RawInput {
	in := RawInput{Path: path}
	for _, id := range ids {
		n, _ := json.Marshal(map[string]any{"formatVersion": 1, "kind": "raid", "nightId": strings.Repeat(id, 64), "loggers": []string{"Example-Logger-Realm"}, "sourceLog": map[string]any{"sha256": sum(b), "bytes": len(b)}, "fights": []any{map[string]any{"type": "boss", "partial": false, "id": strings.Repeat(id, 64)}}})
		in.Nights = append(in.Nights, NightFile{Name: "raid-20260101-" + strings.Repeat(id, 8) + ".json", Bytes: n})
	}
	return in
}

func writeLog(t *testing.T, path string, b []byte, age time.Duration) {
	t.Helper()
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func growManager(t *testing.T, dir string, f Transport) *Manager {
	t.Helper()
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

// The log was scored while the game still wrote to it: the job waits, across a
// restart and without holding up another log, until the log is quiet; then it
// is scored again once and the new score goes out.
func TestGrownLogWaitsThenUploadsANewScore(t *testing.T) {
	f := &growTransport{testTransport: testTransport{linked: true}}
	m := growManager(t, t.TempDir(), f)
	short := []byte("Invented log\n")
	long := append(append([]byte(nil), short...), "Invented rest\n"...)
	a, b := rawInput(t, short), rawInput(t, []byte("Invented other log\n"))
	for _, in := range []RawInput{a, b} {
		if err := m.Enqueue(in); err != nil {
			t.Fatal(err)
		}
	}
	var scores atomic.Int32
	line := make(chan string, 9)
	rescore := func(m *Manager) func(context.Context, RawInput) (RawInput, []string, error) {
		return func(_ context.Context, old RawInput) (RawInput, []string, error) {
			scores.Add(1)
			line <- m.Status().Message
			return scoredAt(old.Path, long, "a"), nil, nil
		}
	}
	m.SetRescorer(rescore(m))
	writeLog(t, a.Path, long, 0)
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 1 })
	m.Close()
	if scores.Load() != 0 {
		t.Fatal("scored while the log was written")
	}

	next := growManager(t, m.dir, f)
	next.SetRescorer(rescore(next))
	next.mu.Lock()
	waiting := next.state.Jobs[0]
	next.mu.Unlock()
	if s := next.Status(); s.Pending != 1 || s.Message != errSourceBusy.Error() || waiting.Stopped || waiting.Failures != 0 {
		t.Fatalf("the waiting job did not survive a restart: %+v %+v", s, waiting)
	}
	writeLog(t, a.Path, long, 2*QuietPeriod)
	later := waiting.RetryAfter.Add(time.Second)
	next.now = func() time.Time { return later }
	next.Start()
	waitStatus(t, next, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	next.Close()
	if got := <-line; got != rescoreLine || scores.Load() != 1 {
		t.Fatalf("scored %d times, line %q", scores.Load(), got)
	}
	if want := []string{sum([]byte("Invented other log\n")), sum(long)}; !reflect.DeepEqual(f.raws, want) {
		t.Fatalf("raw uploads %v, want %v", f.raws, want)
	}
}

// A night the site accepted before the log grew is not sent again; a night
// that is new in the longer log is.
func TestGrownLogKeepsAcceptedNights(t *testing.T) {
	f := &growTransport{testTransport: testTransport{linked: true}, rawErr: errors.New("invented transfer failure")}
	m := growManager(t, t.TempDir(), f)
	short := []byte("Invented log\n")
	long := append(append([]byte(nil), short...), "Invented second night\n"...)
	in := rawInput(t, short)
	if err := m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.SetRescorer(func(_ context.Context, old RawInput) (RawInput, []string, error) {
		return scoredAt(old.Path, long, "a", "c"), nil, nil
	})
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "night") })
	f.mu.Lock()
	f.rawErr = nil
	f.mu.Unlock()
	writeLog(t, in.Path, long, 2*QuietPeriod)
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	m.Close()
	if !reflect.DeepEqual(f.nights, []string{"a", "c"}) || !reflect.DeepEqual(f.raws, []string{sum(short), sum(long)}) {
		t.Fatalf("nights %v, raw %v", f.nights, f.raws)
	}
	if n := strings.Count(f.seen(), "abandon"); n != 1 {
		t.Fatalf("the shorter log's started upload was given up %d times", n)
	}
}

// Another, shortened or missing log is never scored again: a clear error.
func TestReplacedLogStillStops(t *testing.T) {
	for name, c := range map[string]struct {
		now  []byte
		want error
	}{
		"another log": {[]byte("Another invented log, longer\n"), errSourceChanged},
		"shortened":   {[]byte("Inv"), errSourceChanged},
		"missing":     {nil, errSourceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			f := &growTransport{testTransport: testTransport{linked: true}}
			m := growManager(t, t.TempDir(), f)
			in := rawInput(t, []byte("Invented log\n"))
			if err := m.Enqueue(in); err != nil {
				t.Fatal(err)
			}
			var scores atomic.Int32
			m.SetRescorer(func(context.Context, RawInput) (RawInput, []string, error) {
				scores.Add(1)
				return RawInput{}, nil, errors.New("not reached")
			})
			if c.now == nil {
				if err := os.Remove(in.Path); err != nil {
					t.Fatal(err)
				}
			} else {
				writeLog(t, in.Path, c.now, 2*QuietPeriod)
			}
			m.Start()
			s := waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(s.Message, "stopped") })
			if !strings.HasPrefix(s.Message, c.want.Error()) || scores.Load() != 0 || len(f.raws) != 0 {
				t.Fatalf("%q, scored %d times, raw %v", s.Message, scores.Load(), f.raws)
			}
		})
	}
}

// Neither a log that is written to again while it is scored nor a score that
// fails is tried again without a pause; the job is kept.
func TestRescoreNeverLoops(t *testing.T) {
	for _, mode := range []string{"written again", "longer again, old time", "score fails"} {
		t.Run(mode, func(t *testing.T) {
			f := &growTransport{testTransport: testTransport{linked: true}}
			m := growManager(t, t.TempDir(), f)
			long := []byte("Invented log\nInvented rest\n")
			in := rawInput(t, []byte("Invented log\n"))
			if err := m.Enqueue(in); err != nil {
				t.Fatal(err)
			}
			writeLog(t, in.Path, long, 2*QuietPeriod)
			var scores atomic.Int32
			m.SetRescorer(func(_ context.Context, old RawInput) (RawInput, []string, error) {
				scores.Add(1)
				if mode == "score fails" {
					return RawInput{}, nil, errors.New("invented reason")
				}
				if mode != "written again" {
					writeLog(t, old.Path, append(append([]byte(nil), long...), "more\n"...), 2*QuietPeriod)
					return scoredAt(old.Path, long, "a"), nil, nil
				}
				now := time.Now()
				return scoredAt(old.Path, long, "a"), nil, os.Chtimes(old.Path, now, now)
			})
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && scores.Load() == 1 })
			for range 3 {
				m.Wake()
				time.Sleep(30 * time.Millisecond)
			}
			m.mu.Lock()
			job := m.state.Jobs[0]
			m.mu.Unlock()
			if scores.Load() != 1 || !job.RetryAfter.After(time.Now()) || len(f.raws) != 0 {
				t.Fatalf("scored %d times, job %+v, raw %v", scores.Load(), job, f.raws)
			}
			message := m.Status().Message
			if mode == "score fails" && (!job.Stopped || !strings.Contains(message, errRescore.Error()+" invented reason")) {
				t.Fatalf("no clear reason: %q", message)
			}
			if mode != "score fails" && (job.Stopped || job.Failures != 0 || message != errSourceBusy.Error()) {
				t.Fatalf("a wait became a failure: %+v %q", job, message)
			}
		})
	}
}

// A newer score by the user wins over the one the worker is making.
func TestNewerScoreWinsOverRescore(t *testing.T) {
	f := &growTransport{testTransport: testTransport{linked: true}}
	m := growManager(t, t.TempDir(), f)
	long := []byte("Invented log\nInvented rest\n")
	in := rawInput(t, []byte("Invented log\n"))
	if err := m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	writeLog(t, in.Path, long, 2*QuietPeriod)
	m.SetRescorer(func(_ context.Context, old RawInput) (RawInput, []string, error) {
		if err := m.Enqueue(scoredAt(old.Path, long, "a", "c")); err != nil {
			t.Error(err)
		}
		return scoredAt(old.Path, long, "a"), nil, nil
	})
	// The job left the queue just before the worker's score was queued.
	if err := m.enqueue(scoredAt(in.Path, long, "a"), &queued{ID: "gone", Input: in}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("queued a score for a job that is gone: %v", err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	m.Close()
	if !reflect.DeepEqual(f.nights, []string{"a", "c"}) || !reflect.DeepEqual(f.raws, []string{sum(long)}) {
		t.Fatalf("nights %v, raw %v", f.nights, f.raws)
	}
}

// Two new scores of one log: the first leaves the accepted night out, the next
// has it again. It is still known as accepted. The notice for a night left out
// goes with the score that left it out, and other logs' notices stay a week.
func TestGrownLogRemembersANightLeftOut(t *testing.T) {
	f := &growTransport{testTransport: testTransport{linked: true}, rawErr: errors.New("invented transfer failure")}
	m := growManager(t, t.TempDir(), f)
	log := []byte("Invented log\n")
	in := rawInput(t, log)
	if err := m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.state.LeftOut = []leftOutLog{{"old", "Invented old notice.", time.Now().Add(-leftOutFor)}, {"other", "Invented other notice.", time.Now()}}
	m.state.PackNotice = "Invented pack notice."
	m.mu.Unlock()
	var scores atomic.Int32
	m.SetRescorer(func(_ context.Context, old RawInput) (RawInput, []string, error) {
		b, err := os.ReadFile(old.Path)
		if scores.Add(1) == 1 {
			return scoredAt(old.Path, b, "b"), []string{"Invented night a", "Invented night c"}, err
		}
		return scoredAt(old.Path, b, "a", "b"), nil, err
	})
	m.Start()
	for i, want := range []string{
		"Invented other notice. Invented pack notice.",
		"Invented other notice. " + "combat.txt was scored again before its upload. Invented night a; Invented night c. Invented pack notice.",
		"Invented other notice. Invented pack notice.",
	} {
		if i > 0 {
			log = append(log, "Invented rest\n"...)
			if i == 2 {
				f.mu.Lock()
				f.rawErr = nil
				f.mu.Unlock()
			}
			writeLog(t, in.Path, log, 2*QuietPeriod)
			m.Wake()
		}
		waitStatus(t, m, func(s Status) bool {
			f.mu.Lock()
			defer f.mu.Unlock()
			return !s.Busy && len(f.raws) == i+1
		})
		if got := strings.Replace(m.Status().PackMessage, filepath.Base(in.Path), "combat.txt", 1); got != want {
			t.Errorf("score %d: notice %q, want %q", i, got, want)
		}
	}
	m.Close()
	if !reflect.DeepEqual(f.nights, []string{"a", "b"}) {
		t.Fatalf("nights sent %v, want each once", f.nights)
	}
}
