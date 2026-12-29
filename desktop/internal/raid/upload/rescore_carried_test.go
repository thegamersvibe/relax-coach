package upload

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// revisionSite remembers the last revision of the night it received and
// refuses a pack for any other, as the site does. The first raw upload fails;
// the later ones wait for release.
type revisionSite struct {
	packTransport
	stored           string
	raws             int
	entered, release chan struct{}
}

func newRevisionSite(officer bool) *revisionSite {
	return &revisionSite{packTransport: packTransport{testTransport: testTransport{linked: true}, officer: officer}, entered: make(chan struct{}), release: make(chan struct{})}
}

func (f *revisionSite) UploadNight(_ context.Context, n NightFile) (NightResult, error) {
	var h struct{ ContentHash string }
	if err := json.Unmarshal(n.Bytes, &h); err != nil {
		return NightResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stored = h.ContentHash
	f.calls = append(f.calls, "night "+h.ContentHash[:1])
	return NightResult{OK: true, Action: "insert", ID: "row"}, nil
}

func (f *revisionSite) UploadPack(_ context.Context, p PackInput) error {
	var m packManifest
	if err := json.Unmarshal(p.Manifest, &m); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if m.Revision != f.stored {
		f.calls = append(f.calls, "pack "+m.Revision[:1]+" refused")
		return &Refusal{Status: 409, Code: "revision_mismatch"}
	}
	f.calls = append(f.calls, "pack "+m.Revision[:1])
	return nil
}

func (f *revisionSite) UploadRaw(ctx context.Context, _ RawInput) error {
	f.mu.Lock()
	f.calls = append(f.calls, "raw")
	f.raws++
	n := f.raws
	f.mu.Unlock()
	if n == 1 {
		return errors.New("invented transfer failure")
	}
	if n == 2 {
		close(f.entered)
	}
	select {
	case <-f.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// packedScore is a score of b, the log now at path, with one night of this
// revision and its browse pack.
func packedScore(t *testing.T, path string, b []byte, revision string) RawInput {
	t.Helper()
	in := scoredAt(path, b, "a")
	var h map[string]any
	if err := json.Unmarshal(in.Nights[0].Bytes, &h); err != nil {
		t.Fatal(err)
	}
	from, to := strings.Repeat("b", 64), strings.Repeat(revision, 64)
	h["contentHash"] = to
	in.Nights[0].Bytes, _ = json.Marshal(h)
	p := syntheticPack(t, 1)
	p.Manifest = []byte(strings.ReplaceAll(string(p.Manifest), from, to))
	for i := range p.Parts {
		p.Parts[i].Path = strings.ReplaceAll(p.Parts[i].Path, from, to)
	}
	in.Nights[0].Packs = []PackInput{p}
	return in
}

// The site has the night of the shorter log, and the longer log's raw upload
// runs. If the user scores that log now, its night goes out again, before its
// pack; if nobody does, it does not.
func TestOpenedGrownLogSendsItsNightAgain(t *testing.T) {
	for _, c := range []struct {
		name                         string
		officer, open, restart, lost bool
		want                         string
	}{
		{name: "officer", officer: true, open: true, want: "night d,raw,abandon,raw,night e,pack e"},
		{name: "officer after a restart", officer: true, open: true, restart: true, want: "night d,raw,abandon,raw,night e,raw,pack e"},
		{name: "member", open: true, want: "night d,raw,abandon,raw,night e"},
		{name: "member after a restart", open: true, restart: true, want: "night d,raw,abandon,raw,night e,raw"},
		{name: "nobody", officer: true, want: "night d,raw,abandon,raw"},
		{name: "nobody after a restart", officer: true, restart: true, want: "night d,raw,abandon,raw,raw"},
		{name: "queue saved without the memory", officer: true, restart: true, lost: true, want: "night d,raw,abandon,raw,raw"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newRevisionSite(c.officer)
			dir := t.TempDir()
			m := growManager(t, dir, f)
			short := []byte("Invented log\n")
			long := append(append([]byte(nil), short...), "Invented rest\n"...)
			path := rawInput(t, short).Path
			m.SetRescorer(func(_ context.Context, old RawInput) (RawInput, []string, error) {
				return packedScore(t, old.Path, long, "e"), nil, nil
			})
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role != "" })
			first := packedScore(t, path, short, "d")
			first.Nights[0].Packs = nil
			if err := m.Enqueue(first); err != nil {
				t.Fatal(err)
			}
			waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.HasSuffix(f.seen(), "raw") })
			writeLog(t, path, long, 2*QuietPeriod)
			m.Wake()
			select {
			case <-f.entered:
			case <-time.After(3 * time.Second):
				t.Fatalf("the longer log was not uploaded: %s", f.seen())
			}
			if c.restart {
				m.Close()
				if c.lost {
					forgetCarried(t, dir)
				}
				m = growManager(t, dir, f)
				m.status.Role, m.status.IsOfficer = "officer", c.officer
			}
			if c.open {
				if err := m.Enqueue(packedScore(t, path, long, "e")); err != nil {
					t.Fatal(err)
				}
			}
			close(f.release)
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			m.Close()
			if got := f.seen(); got != c.want {
				t.Fatalf("sent %q, want %q; notice %q", got, c.want, m.Status().PackMessage)
			}
		})
	}
}

// forgetCarried takes the memory of carried nights out of the saved queue.
func forgetCarried(t *testing.T, dir string) {
	t.Helper()
	path := filepath.Join(dir, "upload-state.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	if err = json.Unmarshal(b, &state); err != nil {
		t.Fatal(err)
	}
	job := state["jobs"].([]any)[0].(map[string]any)
	if job["nightsAccepted"] == nil || job["nightsCarried"] == nil {
		t.Fatalf("the carried night was not saved: %s", b)
	}
	delete(job, "nightsCarried")
	b, _ = json.Marshal(state)
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}

// The log grows once more, and the user's score of the log before that joins
// the job while the worker scores the longest one: the night is not carried
// over again.
func TestOpenedLogThatGrowsAgainSendsItsNight(t *testing.T) {
	f := &growTransport{testTransport: testTransport{linked: true}, rawErr: errors.New("invented transfer failure")}
	m := growManager(t, t.TempDir(), f)
	logs := [][]byte{[]byte("Invented log\n"), []byte("Invented log\nInvented rest\n"), []byte("Invented log\nInvented rest\nInvented end\n")}
	in := rawInput(t, logs[0])
	opened := false
	m.SetRescorer(func(_ context.Context, old RawInput) (RawInput, []string, error) {
		b, err := os.ReadFile(old.Path)
		if len(b) == len(logs[2]) && !opened {
			opened = true
			if e := m.Enqueue(scoredAt(old.Path, logs[1], "a")); e != nil {
				t.Error(e)
			}
		}
		return scoredAt(old.Path, b, "a"), nil, err
	})
	if err := m.Enqueue(scoredAt(in.Path, logs[0], "a")); err != nil {
		t.Fatal(err)
	}
	m.Start()
	raws := func(n int) func(Status) bool {
		return func(s Status) bool {
			f.mu.Lock()
			defer f.mu.Unlock()
			return !s.Busy && len(f.raws) == n
		}
	}
	waitStatus(t, m, raws(1))
	writeLog(t, in.Path, logs[1], 2*QuietPeriod)
	m.Wake()
	waitStatus(t, m, raws(2))
	f.mu.Lock()
	f.rawErr = nil
	f.mu.Unlock()
	writeLog(t, in.Path, logs[2], 2*QuietPeriod)
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	m.Close()
	if !opened || !reflect.DeepEqual(f.nights, []string{"a", "a"}) || !reflect.DeepEqual(f.raws, []string{sum(logs[0]), sum(logs[1]), sum(logs[2])}) {
		t.Fatalf("opened %v, nights %v, raw %v", opened, f.nights, f.raws)
	}
}

// Two nights were carried over and the user's score has one of them: only that
// one is sent again.
func TestOpenedNightLeavesOtherCarriedNights(t *testing.T) {
	m := growManager(t, t.TempDir(), &testTransport{linked: true})
	short, long := []byte("Invented log\n"), []byte("Invented log\nInvented rest\n")
	path := rawInput(t, short).Path
	if err := m.Enqueue(scoredAt(path, short, "a", "c")); err != nil {
		t.Fatal(err)
	}
	old := &m.state.Jobs[0]
	for _, n := range old.Input.Nights {
		acceptNight(old, n)
	}
	m.activeID = old.ID
	if err := m.enqueue(scoredAt(path, long, "a", "c"), old, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Enqueue(scoredAt(path, long, "a")); err != nil {
		t.Fatal(err)
	}
	job := m.state.Jobs[0]
	a, c := job.Input.Nights[0], job.Input.Nights[1]
	if len(m.state.Jobs) != 1 || nightAccepted(job, a) || !nightAccepted(job, c) || !reflect.DeepEqual(job.NightsCarried, []string{nightIdentity(c)}) || !reflect.DeepEqual(job.NightsDone, []string{nightKey(c)}) {
		t.Fatalf("carried %v, done %v, accepted %v", job.NightsCarried, job.NightsDone, job.NightsAccepted)
	}
}
