package upload

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	r5Retry    = "Waiting to retry the combat log upload. The local file is kept."
	r5Queued   = "Waiting for the combat log to be quiet for five minutes."
	r5Verify   = "Waiting for combat log verification. The local file is kept."
	r5Uploaded = "Raw combat log uploaded and confirmed. The local file is kept."
)

// r5WaitingLines are the lines that claim a job exists and waits. None may be
// shown while the queue is empty.
var r5WaitingLines = []string{errSourceBusy.Error(), r5Queued, r5Retry, r5Verify, UploadOnlySiteHeld}

func r5NoWaitingOnEmpty(t *testing.T, s Status, calls string) {
	t.Helper()
	if s.Pending != 0 {
		return
	}
	for _, line := range r5WaitingLines {
		if s.Message == line {
			t.Fatalf("empty queue shows a waiting line: %+v calls=%s", s, calls)
		}
	}
}

// r5HookTransport runs one hook while the worker's /me is out (the manager
// lock is not held then), so a writer can race a pass deterministically.
type r5HookTransport struct {
	*siteTransport
	hookMu sync.Mutex
	hook   func()
}

func (h *r5HookTransport) Me(ctx context.Context) (Identity, error) {
	h.hookMu.Lock()
	fn := h.hook
	h.hook = nil
	h.hookMu.Unlock()
	if fn != nil {
		fn()
	}
	return h.siteTransport.Me(ctx)
}

func (h *r5HookTransport) setHook(fn func()) {
	h.hookMu.Lock()
	h.hook = fn
	h.hookMu.Unlock()
}

func r5Progress(t *testing.T, m *Manager) string {
	t.Helper()
	progress := FinishProgress{VerifiedParts: 1, TotalParts: 2}
	m.mu.Lock()
	m.activeID = "synthetic-r5-progress"
	m.mu.Unlock()
	ctx := m.progressContext(context.Background(), "synthetic-r5-progress")
	ctx.Value(finishProgressKey{}).(func(FinishProgress))(progress)
	m.mu.Lock()
	m.activeID = ""
	m.mu.Unlock()
	return progress.text()
}

// Every path that leaves the queue empty ends on the linked idle line or on
// the correct removal/completion line, never on a waiting line.
func TestStatusR5EmptyQueue(t *testing.T) {
	settled := func(t *testing.T, f *siteTransport) *Manager {
		t.Helper()
		m, err := newManager(t.TempDir(), f, true)
		if err != nil {
			t.Fatal(err)
		}
		m.retryBase = time.Hour
		m.Start()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role == "officer" })
		return m
	}
	// Pin: the first (full) pass with nothing queued.
	t.Run("full-pass", func(t *testing.T) {
		f := newSiteTransport(true)
		m := settled(t, f)
		defer m.Close()
		if s := m.Status(); s.Pending != 0 || s.Message != toggleLinked {
			t.Fatalf("full pass: %+v", s)
		}
	})
	// Pin: a successful refresh-only pass with nothing queued.
	t.Run("refresh", func(t *testing.T) {
		f := newSiteTransport(true)
		m := settled(t, f)
		defer m.Close()
		if s := recoveryRefresh(t, m, f, time.Now().Add(MeRefreshInterval+time.Second)); s.Pending != 0 || s.Message != toggleLinked {
			t.Fatalf("refresh: %+v", s)
		}
	})
	// Pin: recovery after a failed /me with nothing queued.
	t.Run("recovery", func(t *testing.T) {
		f := newSiteTransport(true)
		m := settled(t, f)
		defer m.Close()
		at := time.Now()
		f.set(true, &Refusal{Status: 403, Code: "blocked"})
		recoveryRefresh(t, m, f, at.Add(MeRefreshInterval+time.Second))
		f.set(true, nil)
		if s := recoveryRefresh(t, m, f, at.Add(2*MeRefreshInterval+2*time.Second)); s.Pending != 0 || s.Message != toggleLinked {
			t.Fatalf("recovery: %+v", s)
		}
	})
	// Red on d283a15: a plain refresh answers off while the upload-only job
	// waits for a quiet file. The job is removed, so the line is idle.
	t.Run("off-removal-unselected", func(t *testing.T) {
		f := newSiteTransport(true)
		m, err := newManager(t.TempDir(), f, true)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		if _, err := m.Officer(context.Background()); err != nil {
			t.Fatal(err)
		}
		_, in := foundInput(t, []byte("synthetic r5 off unselected\n"))
		at := time.Now()
		if err := os.Chtimes(in.Path, at, at); err != nil {
			t.Fatal(err)
		}
		m.now = func() time.Time { return at }
		if err := m.Enqueue(in); err != nil {
			t.Fatal(err)
		}
		m.Start()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == errSourceBusy.Error() })
		f.set(false, nil)
		recoveryRefresh(t, m, f, at.Add(MeRefreshInterval+time.Second))
		workerDrained(t, m)
		s := m.Status()
		r5NoWaitingOnEmpty(t, s, f.seen())
		if s.Pending != 0 || s.Message != toggleLinked || s.PackMessage != UploadOnlySiteOffRemoved || strings.Contains(f.seen(), "raw") {
			t.Fatalf("off removal: %+v calls=%s", s, f.seen())
		}
		if s = recoveryRefresh(t, m, f, at.Add(2*MeRefreshInterval+2*time.Second)); s.Message != toggleLinked || s.Pending != 0 {
			t.Fatalf("later refresh: %+v", s)
		}
	})
	// Pin: the selected upload-only job removed by off keeps the removal line.
	t.Run("off-removal-selected", func(t *testing.T) {
		f := newSiteTransport(true)
		m, _ := queueOnSite(t, f)
		defer m.Close()
		m.retryBase = time.Hour
		f.set(false, nil)
		m.Start()
		s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 && strings.Contains(f.seen(), "me") })
		workerDrained(t, m)
		s = m.Status()
		if s.Message != UploadOnlySiteOffRemoved || s.PackMessage != UploadOnlySiteOffRemoved || strings.Contains(f.seen(), "raw") {
			t.Fatalf("selected removal: %+v calls=%s", s, f.seen())
		}
		s = recoveryRefresh(t, m, f, time.Now().Add(MeRefreshInterval+time.Second))
		r5NoWaitingOnEmpty(t, s, f.seen())
		if s.Message != UploadOnlySiteOffRemoved || s.Pending != 0 {
			t.Fatalf("removal line lost: %+v", s)
		}
	})
	// Pin: completion shows its confirmation; a later refresh never invents a
	// waiting line for the empty queue.
	t.Run("completion", func(t *testing.T) {
		f := newSiteTransport(true)
		m, err := newManager(t.TempDir(), f, true)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		m.retryBase = time.Hour
		if err := m.Enqueue(rawInput(t, []byte("synthetic r5 completion\n"))); err != nil {
			t.Fatal(err)
		}
		m.Start()
		s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
		workerDrained(t, m)
		s = m.Status()
		if s.Message != r5Uploaded || strings.Count(f.seen(), "raw") != 1 {
			t.Fatalf("completion: %+v calls=%s", s, f.seen())
		}
		s = recoveryRefresh(t, m, f, time.Now().Add(MeRefreshInterval+time.Second))
		r5NoWaitingOnEmpty(t, s, f.seen())
		if s.Message != r5Uploaded {
			t.Fatalf("completion line replaced: %+v", s)
		}
	})
	// Red on d283a15: a Found job queued while a refresh /me is out, then
	// removed by that /me's off answer, must not leave the enqueue line.
	for _, failed := range []bool{false, true} {
		t.Run(fmt.Sprintf("enqueue-during-off/failed=%v", failed), func(t *testing.T) {
			f := newSiteTransport(true)
			h := &r5HookTransport{siteTransport: f}
			m, err := newManager(t.TempDir(), h, true)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			m.retryBase = time.Hour
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role == "officer" && s.Message == toggleLinked })
			at := time.Now()
			step := at
			if failed {
				blocked := &Refusal{Status: 403, Code: "blocked"}
				f.set(true, blocked)
				step = step.Add(MeRefreshInterval + time.Second)
				if s := recoveryRefresh(t, m, f, step); s.Message != blocked.Error() {
					t.Fatalf("failure not shown: %+v", s)
				}
				// A successful Officer answer re-enables Upload log without a
				// worker pass: the worker's failure still owns the line.
				f.set(true, nil)
				if _, err := m.Officer(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			_, in := foundInput(t, []byte("synthetic r5 enqueue during off\n"))
			var enqueueErr error
			h.setHook(func() { enqueueErr = m.Enqueue(in) })
			f.set(false, nil)
			recoveryRefresh(t, m, f, step.Add(MeRefreshInterval+time.Second))
			workerDrained(t, m)
			s := m.Status()
			if enqueueErr != nil {
				t.Fatal(enqueueErr)
			}
			r5NoWaitingOnEmpty(t, s, f.seen())
			if s.Pending != 0 || s.Message != toggleLinked || s.PackMessage != UploadOnlySiteOffRemoved || strings.Contains(f.seen(), "raw") {
				t.Fatalf("raced enqueue then removal: %+v calls=%s", s, f.seen())
			}
		})
	}
}

// A non-stopped job the worker does not select states its own reason.
func TestStatusR5UnselectedReasons(t *testing.T) {
	at := time.Now()
	found := RawInput{Found: &Found{}}
	for _, tc := range []struct {
		name          string
		serverScoring bool
		site          siteSwitch
		jobs          []queued
		want          string
	}{
		// Red on d283a15: upload-only held by an off answer before removal.
		{"upload-only/site-off", true, siteOff, []queued{{Input: found}}, UploadOnlySiteOff},
		// Red on d283a15: upload-only in a build that never sends it.
		{"upload-only/build-off", false, siteOn, []queued{{Input: found}}, UploadOnlyOff},
		// Pins.
		{"upload-only/site-unknown", true, siteUnknown, []queued{{Input: found, RetryAfter: at.Add(time.Hour)}}, UploadOnlySiteHeld},
		{"upload-only/quiet", true, siteOn, []queued{{Input: found, RetryAfter: at.Add(time.Hour)}}, errSourceBusy.Error()},
		{"scored/quiet", true, siteOn, []queued{{RetryAfter: at.Add(time.Hour)}}, errSourceBusy.Error()},
		{"scored/retry", true, siteOn, []queued{{Failures: 1, RetryAfter: at.Add(time.Hour)}}, r5Retry},
		{"scored/verifying", true, siteOn, []queued{{Verifying: true, RetryAfter: at.Add(time.Hour)}}, r5Verify},
		{"empty/site-off", true, siteOff, nil, toggleLinked},
		{"empty/site-unknown", true, siteUnknown, nil, toggleLinked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &Manager{state: uploadState{Jobs: tc.jobs}, now: func() time.Time { return at }, serverScoring: tc.serverScoring, site: tc.site}
			if got := m.queueNoticeLocked(); got != tc.want {
				t.Fatalf("notice=%q want=%q", got, tc.want)
			}
		})
	}
	// Pin: an active quota is stated by Status from the current gate, so it
	// cannot outlive QuotaUntil in the stored line.
	t.Run("quota", func(t *testing.T) {
		f := newSiteTransport(true)
		m, err := newManager(t.TempDir(), f, true)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		m.mu.Lock()
		m.now = func() time.Time { return at }
		s := m.state
		s.Jobs = []queued{{ID: "r5-quota", Input: rawInput(t, []byte("synthetic r5 quota\n"))}}
		s.QuotaUntil = at.Add(time.Hour)
		err = m.saveLocked(s)
		m.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if st := m.Status(); st.Message != QuotaNotice || st.Pending != 1 {
			t.Fatalf("quota: %+v", st)
		}
		m.mu.Lock()
		m.now = func() time.Time { return at.Add(2 * time.Hour) }
		m.mu.Unlock()
		if st := m.Status(); st.Message == QuotaNotice {
			t.Fatalf("expired quota still shown: %+v", st)
		}
	})
}

// Bounded transition table: pass kind x final site answer x queue x prior
// /me failure x newer unrelated notice. The expected line is a function of
// the state after the pass, except that a refresh-only pass which changed
// nothing keeps its line and a recovered failure yields to a newer writer.
func TestStatusR5TransitionTable(t *testing.T) {
	jobs := []string{"empty", "found-quiet", "retry", "held"}
	for _, pass := range []string{"refresh", "full"} {
		for _, site := range []string{"on", "off", "unknown"} {
			for _, job := range jobs {
				for _, fail := range []bool{false, true} {
					for _, newer := range []bool{false, true} {
						name := fmt.Sprintf("%s/%s/%s/fail=%v/newer=%v", pass, site, job, fail, newer)
						t.Run(name, func(t *testing.T) { r5Transition(t, pass, site, job, fail, newer) })
					}
				}
			}
		}
	}
}

func r5Transition(t *testing.T, pass, site, job string, fail, newer bool) {
	base := time.Now()
	at := func(step int) time.Time { return base.Add(time.Duration(step) * (MeRefreshInterval + time.Second)) }
	f := newSiteTransport(true)
	dir := t.TempDir()
	m, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { m.Close() }()
	m.now = func() time.Time { return base }
	m.retryBase = time.Hour
	var jobsState []queued
	switch job {
	case "found-quiet", "held":
		_, in := foundInput(t, []byte("synthetic r5 table "+job+"\n"))
		now := time.Now() // the file is still being written if it is ever selected
		if err := os.Chtimes(in.Path, now, now); err != nil {
			t.Fatal(err)
		}
		q := queued{ID: "r5-" + job, Input: in}
		if job == "found-quiet" {
			q.RetryAfter = base.Add(24 * time.Hour)
		}
		jobsState = []queued{q}
	case "retry":
		jobsState = []queued{{ID: "r5-retry", Input: rawInput(t, []byte("synthetic r5 table retry\n")), Failures: 1, RetryAfter: base.Add(24 * time.Hour)}}
	}
	m.mu.Lock()
	s := m.state
	s.Jobs = jobsState
	err = m.saveLocked(s)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if job == "held" {
		f.answer(unknownSite)
	}
	// Settle: the first full pass learns the role and writes the current line.
	settledLine := map[string]string{"empty": toggleLinked, "found-quiet": errSourceBusy.Error(), "retry": r5Retry, "held": UploadOnlySiteHeld}[job]
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role == "officer" && s.Message == settledLine })
	blocked := &Refusal{Status: 403, Code: "blocked"}
	final := func() {
		switch site {
		case "on":
			f.set(true, nil)
		case "off":
			f.set(false, nil)
		case "unknown":
			f.answer(unknownSite)
		}
	}
	progress := ""
	if pass == "refresh" {
		if fail {
			f.set(true, blocked)
			if s := recoveryRefresh(t, m, f, at(1)); s.Message != blocked.Error() {
				t.Fatalf("failure not shown: %+v", s)
			}
		}
		if newer {
			progress = r5Progress(t, m)
		}
		final()
		recoveryRefresh(t, m, f, at(2))
	} else {
		m.Close()
		if fail {
			f.set(true, blocked)
		} else {
			final()
		}
		calls := strings.Count(f.seen(), "me")
		m, err = newManager(dir, f, true)
		if err != nil {
			t.Fatal(err)
		}
		m.now = func() time.Time { return at(1) }
		m.retryBase = time.Hour
		if !fail && newer {
			progress = r5Progress(t, m)
		}
		m.Start()
		waitStatus(t, m, func(Status) bool { return strings.Count(f.seen(), "me") > calls })
		waitStatus(t, m, func(s Status) bool { return !s.Busy })
		if fail {
			if s := m.Status(); s.Message != blocked.Error() {
				t.Fatalf("restart failure not shown: %+v", s)
			}
			if newer {
				progress = r5Progress(t, m)
			}
			final()
			recoveryRefresh(t, m, f, at(2))
		}
	}
	workerDrained(t, m)
	got := m.Status()
	calls := f.seen()

	found := job == "found-quiet" || job == "held"
	dropped := found && site == "off"
	heldAfter := found && site == "unknown"
	selectedAfter := job == "held" && site == "on"
	// manager.go refreshOnly: role known, nothing due, no held upload-only.
	refreshKind := pass == "refresh" && job != "held" && !(job == "found-quiet" && fail)
	derived := func() string {
		switch {
		case dropped || job == "empty":
			return toggleLinked
		case heldAfter:
			return UploadOnlySiteHeld
		case job == "found-quiet":
			return errSourceBusy.Error()
		case job == "retry":
			return r5Retry
		}
		return "unexpected case"
	}
	var want string
	switch {
	case selectedAfter:
		want = errSourceBusy.Error() // the job is now sent and its file is still written
	case fail && newer:
		want = progress // a newer writer owns the recovered failure's line
	case refreshKind && !fail && !dropped && !heldAfter:
		// Nothing changed: the worker's settled line stays. A line written
		// outside a pass with no /me failure to supersede owns nothing, so
		// the newer notice yields to the queue's line.
		want = settledLine
	default:
		want = derived()
	}
	wantPending := 1
	if dropped || job == "empty" {
		wantPending = 0
	}
	r5NoWaitingOnEmpty(t, got, calls)
	if got.Message != want || got.Pending != wantPending || strings.Contains(calls, "raw") {
		t.Fatalf("status %+v\nwant message=%q pending=%d calls=%s", got, want, wantPending, calls)
	}
	if dropped && got.PackMessage != UploadOnlySiteOffRemoved {
		t.Fatalf("removal notice missing: %+v", got)
	}
}
