package upload

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// buiden's PR #192 seed (R7_SEED=1797185994150866421, step 230), reduced by
// delta debugging to 7 events. A raw job is refused (notice id n) while a
// busy job sets the queue's line; uploads go off, the busy job's wait ends,
// uploads come back on, and the next pass sends the now-quiet job to the same
// refusing site: a NEW refusal (notice id > n) with the same text. Production
// was right; the reference equated equal-valued notices (no event id) and
// wanted the queue's line. statusNotice now carries an event id (seq).
func TestStatusR8BuidenSeedReduced(t *testing.T) {
	r7Run(t, 0, 0, strings.Fields("enqueue-scored-busy~ raw-release#0~ raw-block raw-refused~ disable~ time-minute~ enable~"))
}

// r8RelinkTransport holds its raw send after reporting progress; the test
// relinks while it is held, then the send's final confirm (under the new
// link's token) succeeds.
type r8RelinkTransport struct {
	*siteTransport
	gen     atomic.Uint64
	reached chan struct{}
	release chan struct{}
}

func (x *r8RelinkTransport) linkGeneration() uint64 { return x.gen.Load() }
func (x *r8RelinkTransport) UploadRaw(ctx context.Context, in RawInput) error {
	if report, ok := ctx.Value(finishProgressKey{}).(func(FinishProgress)); ok {
		report(FinishProgress{VerifiedParts: 1, TotalParts: 2})
	}
	x.reached <- struct{}{}
	select {
	case <-x.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return x.siteTransport.UploadRaw(ctx, in)
}

// hermes ruling (r8 fix 4): an upload whose final confirm used the NEW link's
// token and succeeded is the new link's result: accepted, shown as uploaded.
func TestStatusR8NewTokenConfirmIsUploaded(t *testing.T) {
	x := &r8RelinkTransport{siteTransport: newSiteTransport(true), reached: make(chan struct{}, 2), release: make(chan struct{}, 2)}
	m, err := newManager(t.TempDir(), x, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.retryBase = time.Hour
	r5Queue(t, m, rawInput(t, []byte("synthetic r8 new-token confirm\n")))
	m.Start()
	select {
	case <-x.reached:
	case <-time.After(10 * time.Second):
		t.Fatal("the transfer never started")
	}
	x.gen.Add(1) // relinked while the transfer runs
	x.release <- struct{}{}
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if s.Message != r5Uploaded {
		t.Fatalf("a send confirmed under the new link: %+v, want %q", s, r5Uploaded)
	}
	m.Wake()
	r5Wakes(t, m)
	if s := m.Status(); s.Message != r5Uploaded || s.Pending != 0 {
		t.Fatalf("after a wake: %+v, want the result still", s)
	}
}

// The property test's reference model is written from the spec table, not
// from production: none of its functions calls a function or method that the
// package's production files declare.
func TestStatusR8ReferenceCallsNoProduction(t *testing.T) {
	fset := token.NewFileSet()
	prod, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	declared := map[string]bool{}
	for _, pkg := range prod {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok {
					declared[fn.Name.Name] = true
				}
			}
		}
	}
	file, err := parser.ParseFile(fset, "status_r7_test.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	reference := map[string]bool{"r8UploadOnly": true, "r8QueueRow": true, "r7QueueLine": true, "r7Derive": true, "active": true, "current": true}
	seen := map[string]bool{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || !reference[fn.Name.Name] {
			continue
		}
		seen[fn.Name.Name] = true
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := ""
			switch f := call.Fun.(type) {
			case *ast.Ident:
				name = f.Name
			case *ast.SelectorExpr:
				name = f.Sel.Name
			}
			if declared[name] {
				t.Errorf("reference %s calls production %s at %s", fn.Name.Name, name, fset.Position(call.Pos()))
			}
			return true
		})
	}
	if len(seen) != len(reference) {
		t.Fatalf("found %d of %d reference functions", len(seen), len(reference))
	}
}

// r8GenTransport is a site transport whose link generation the test moves.
type r8GenTransport struct {
	*siteTransport
	gen    atomic.Uint64
	refuse error // when set, every raw send is refused with it
	sends  atomic.Int32
}

func (x *r8GenTransport) linkGeneration() uint64 { return x.gen.Load() }
func (x *r8GenTransport) UploadRaw(ctx context.Context, in RawInput) error {
	x.sends.Add(1)
	if x.refuse != nil {
		return x.refuse
	}
	return x.siteTransport.UploadRaw(ctx, in)
}

// r8InBackoff: a failed /me puts a ready job in the worker's retry backoff;
// Officer's answered /me then ends the failed-/me notice (Mani's R1 setup).
func r8InBackoff(t *testing.T) (*Manager, *r8GenTransport) {
	t.Helper()
	x := &r8GenTransport{siteTransport: newSiteTransport(true)}
	m, err := newManager(t.TempDir(), x, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.retryBase = time.Hour
	offline := errors.New("synthetic offline")
	x.set(true, offline)
	r5Queue(t, m, rawInput(t, []byte("synthetic r8 backoff\n")))
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == offline.Error() })
	x.set(true, nil)
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	return m, x
}

func r8RetryLine(m *Manager) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return "An upload attempt failed; retrying at " + m.retryAt.Local().Format("15:04") + ". The local file is kept."
}

const r8RetryNow = "Retrying the upload now."

func r8IsRetry(line string) bool {
	return line == r8RetryNow || strings.HasPrefix(line, "An upload attempt failed; retrying at ")
}

// Row 7 (design page): the backoff line says when, from the deadline.
func TestStatusR8BackoffRowSaysWhen(t *testing.T) {
	m, _ := r8InBackoff(t)
	if s, want := m.Status(), r8RetryLine(m); s.Message != want {
		t.Fatalf("ready job in the worker's backoff: %q, want %q", s.Message, want)
	}
}

// R1b: a relink (new link generation) ends the old link's retry deadline.
func TestStatusR8R1bRelinkEndsRetryLine(t *testing.T) {
	m, x := r8InBackoff(t)
	if s := m.Status(); !r8IsRetry(s.Message) {
		t.Fatalf("before the relink: %q, want the retry line", s.Message)
	}
	x.gen.Add(1)
	if s := m.Status(); r8IsRetry(s.Message) {
		t.Fatalf("after a relink: %q, want no retry line under the new link", s.Message)
	}
}

// R1c: a manual wake releases the worker early; once it runs the retried
// pass, the retry line is gone.
func TestStatusR8R1cManualWakeEndsRetryLine(t *testing.T) {
	m, _ := r8InBackoff(t)
	m.Wake()
	s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if r8IsRetry(s.Message) || s.Message != r5Uploaded {
		t.Fatalf("after the retried pass: %+v, want %q and no retry line", s, r5Uploaded)
	}
}

// R1d: the deadline has passed and the worker has not run yet: "Retrying the
// upload now.", never the quiet-wait line.
func TestStatusR8R1dDeadlinePassedRetryingNow(t *testing.T) {
	m, _ := r8InBackoff(t)
	m.mu.Lock()
	due := m.retryAt.Add(time.Second)
	m.now = func() time.Time { return due }
	m.mu.Unlock()
	if s := m.Status(); s.Message != r8RetryNow {
		t.Fatalf("deadline passed, worker not run: %q, want %q", s.Message, r8RetryNow)
	}
}

// C6: disable->enable (a new enablement epoch) ends a refusal's notice. Re-
// enabling resumes the stopped job (resumeJobs), so the same site may refuse
// it again: that is a NEW event (a later notice id, a second send). The old
// refusal itself never shows after re-enable, read straight away or later.
func TestStatusR8C6ReenableEndsRefusal(t *testing.T) {
	reason := &Refusal{Status: 400, Code: "bad_request"}
	x := &r8GenTransport{siteTransport: newSiteTransport(true), refuse: reason}
	m, err := newManager(t.TempDir(), x, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.retryBase = time.Hour
	r5Queue(t, m, rawInput(t, []byte("synthetic r8 refusal\n")))
	m.Start()
	refused := reason.Error() + " This upload has stopped; local files are kept."
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == refused })
	m.mu.Lock()
	old := m.notice.seq
	m.mu.Unlock()
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		m.mu.Lock()
		seq := m.notice.seq
		m.mu.Unlock()
		if s := m.Status(); s.Message == refused && seq == old {
			t.Fatalf("%s: the old refusal (notice %d) shows again: %+v", when, old, s)
		}
	}
	m.mu.Lock() // re-enable and read before the worker can run a pass
	if err := m.setEnabledLocked(true); err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	n := m.notice
	m.mu.Unlock()
	if n.seq == old && n.text != "" {
		t.Fatalf("right after re-enable: the old refusal %d is still the notice", old)
	}
	check("right after re-enable")
	r5Wakes(t, m)
	check("after the resumed job's pass")
	if s := m.Status(); s.Message == refused && x.sends.Load() < 2 {
		t.Fatalf("refusal shown with no new send: %+v", s)
	}
}

// C6 past C2: the queue line comes from the first active job. A busy job B
// queued first keeps that line; job A behind it is refused and stopped. On
// re-enable A resumes behind B, so the queue line (the notice's basis) is
// unchanged and only C6 can end the old refusal. Read before the worker runs.
func TestStatusR8C6ReenableEndsRefusalSameQueueLine(t *testing.T) {
	reason := &Refusal{Status: 400, Code: "bad_request"}
	x := &r8GenTransport{siteTransport: newSiteTransport(true), refuse: reason}
	dir := t.TempDir()
	m, err := newManager(dir, x, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.retryBase = time.Hour
	queue := func(name string, quiet bool) {
		path := filepath.Join(dir, name, "WoWCombatLog.txt")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("synthetic r8 c6 "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		in, _ := foundInput(t, b)
		at := time.Now()
		if quiet {
			at = at.Add(-2 * QuietPeriod)
		}
		_ = os.Chtimes(in.Path, at, at)
		r5Queue(t, m, in)
	}
	m.Start()
	queue("b-busy", false)
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == errSourceBusy.Error() })
	queue("a-quiet", true)
	refused := reason.Error() + " This upload has stopped; local files are kept."
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == refused })
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.notice
	if err := m.setEnabledLocked(true); err != nil {
		t.Fatal(err)
	}
	if line := m.queueNoticeLocked(); line != old.basis {
		t.Fatalf("setup: the queue line changed at re-enable (%q -> %q); C2 would clear it", old.basis, line)
	}
	if m.notice.seq == old.seq && m.notice.text != "" {
		t.Fatalf("after re-enable with an unchanged queue line: the old refusal (notice %d) is still the notice", old.seq)
	}
	if line := m.lineLocked(statusView{linked: m.transport.Linked()}); line == refused {
		t.Fatalf("after re-enable: the old refusal still shows: %q", line)
	}
}

// r8b: the generator's backoff macro found the reference keyed the retry
// deadline on its value. A raw failure at gen 0 sets a deadline; after a
// relink a failed /me pass sets a NEW deadline with the same value (clock not
// moved). Production shows row 7 (right); the reference now keys on retrySeq.
func TestStatusR8bRetryDeadlineIdentityReduced(t *testing.T) {
	r7Run(t, 0, 0, strings.Fields("raw-fail~ enqueue-scored-quiet~ enable~ relink~ me-fail~ enqueue-scored-quiet~ me-on~ officer~"))
}

// r8c: the race-live flake (seed 1797199429209053783, step 183), reduced. The
// job's pass fails /me under gen 0 and sets a new retry deadline; the worker
// settles (^, no look), then the relink moves to gen 1. The deadline is the gen-0
// pass's output, so the relink ends it: the queue line (production, right).
// The reference had stamped it with the gen at its first look (1).
func TestStatusR8cDeadlineBelongsToItsPass(t *testing.T) {
	r7Run(t, 0, 0, strings.Fields("me-fail officer raw-block ^relink~"))
}

// r8c: plain full run seed 1797202702991093745 step 194 (class R2), reduced
// and settled. The second stop-job's save stops the last job, so the queue line
// moves to the stopped line and C2 ends the "uploaded" notice at that save.
// The pass woken right after it (!) resumes both jobs, whose cooldown is due
// (production stops a job with a cooldown), so the look sees the old basis
// again. The clear was explained at the save; the reference had compared the
// queue line only at its looks.
func TestStatusR8cBasisMovedAtStopSave(t *testing.T) {
	r7Run(t, 0, 0, strings.Fields("enqueue-scored-busy~ enqueue-scored-busy~ raw-block~ time-minute~ unlink-notice~ release-held~ stop-job#0~ stop-job#0!~"))
}

// r8e: plain full run seed 1797204018920817900 step 188 (class R2; also red at
// 9918175), reduced. Officer's /me says the site is off while an upload-only job
// is queued: learning it, the queue line becomes the off line and C2 ends the
// notice. The worker then removes the job and the next look shows the old line
// again. The reference now counts C2 at a site learn between two looks.
func TestStatusR8cSiteLearnMovedBasis(t *testing.T) {
	r7Run(t, 0, 0, strings.Fields("raw-block~ enqueue-scored-busy~ enqueue-upload-only#1~ replace-job#0~ stop-job#0~ enqueue-scored-busy~ me-off~ officer~"))
}
