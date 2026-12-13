package upload

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// r7UnderlyingLocked is the line under the overlays the old Status laid over
// its stored line (quota, relink notice, off): what Status
// shows once they lift. Tests that pinned the stored line under an overlay
// read this instead (the stored line no longer exists). Caller holds m.mu.
func r7UnderlyingLocked(m *Manager) string {
	for _, row := range statusRows {
		if row.name == "quota" || row.name == "relink" || row.name == "off" {
			continue
		}
		if line, ok := row.line(m); ok {
			return line
		}
	}
	return ""
}

// The status line is derived, never stored: no code in the package assigns
// a status Message except Status itself, and nothing outside it reads one.
func TestStatusR7MessageIsDerivedOnly(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				inStatus := fn.Recv != nil && fn.Name.Name == "Status"
				ast.Inspect(fn, func(n ast.Node) bool {
					sel, ok := n.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "Message" {
						return true
					}
					if x, ok := sel.X.(*ast.SelectorExpr); ok && x.Sel.Name == "status" {
						t.Errorf("stored status line used at %s", fset.Position(sel.Pos()))
					}
					if inStatus {
						found++
					} else if id, ok := sel.X.(*ast.Ident); ok && id.Name == "s" {
						t.Errorf("status Message set outside Status at %s", fset.Position(sel.Pos()))
					}
					return true
				})
			}
		}
	}
	if found != 1 {
		t.Fatalf("Status sets the line %d times, want once", found)
	}
}

// r7Transport is a linked site with a device link generation, a relink
// notice, and a scripted raw result. After blockNext, the next raw send
// reports transfer progress and holds until released or cancelled.
type r7Transport struct {
	*siteTransport
	gen        atomic.Uint64
	linkNotice string // read and written under the manager's lock
	rawErr     atomic.Pointer[error]
	blockNext  atomic.Bool
	blocked    atomic.Bool
	release    chan struct{}
}

func (x *r7Transport) linkGeneration() uint64 { return x.gen.Load() }
func (x *r7Transport) LinkNotice() string     { return x.linkNotice }
func (x *r7Transport) UploadRaw(ctx context.Context, in RawInput) error {
	if x.blockNext.CompareAndSwap(true, false) {
		if report, ok := ctx.Value(finishProgressKey{}).(func(FinishProgress)); ok {
			report(FinishProgress{VerifiedParts: 1, TotalParts: 2})
		}
		x.blocked.Store(true)
		select {
		case <-x.release:
		case <-ctx.Done():
		}
		x.blocked.Store(false)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if e := x.rawErr.Load(); e != nil && *e != nil {
		x.add("raw")
		return *e
	}
	return x.siteTransport.UploadRaw(ctx, in)
}

// r7Snap is the live state Status reads, taken under the manager's lock.
type r7Snap struct {
	jobs          []queued
	site          siteSwitch
	serverScoring bool
	enabled       bool
	linked        bool
	linkNotice    string
	quotaUntil    time.Time
	now           time.Time
	activeID      string
	progress      string
	notice        statusNotice
	gen           uint64
	revision      uint64
}

func r7Take(m *Manager, x *r7Transport) r7Snap {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.linkLocked()
	return r7Snap{
		jobs: append([]queued(nil), m.state.Jobs...), site: m.site, serverScoring: m.serverScoring,
		enabled: m.enabledLocked(), linked: m.transport.Linked(), linkNotice: x.linkNotice,
		quotaUntil: m.state.QuotaUntil, now: m.now(), activeID: m.activeID, progress: m.progress,
		notice: m.notice, gen: x.gen.Load(), revision: m.status.Revision,
	}
}

func (s r7Snap) same(o r7Snap) bool {
	return s.revision == o.revision && s.site == o.site && s.enabled == o.enabled && s.linked == o.linked &&
		s.linkNotice == o.linkNotice && s.quotaUntil.Equal(o.quotaUntil) && s.now.Equal(o.now) &&
		s.activeID == o.activeID && s.progress == o.progress && s.gen == o.gen && len(s.jobs) == len(o.jobs)
}

// r7QueueLine is the reference queue line, written from the queue rules
// (UPLOAD.md status), independently of queueNoticeLocked.
func r7QueueLine(s r7Snap) string {
	offer := s.serverScoring && s.site == siteOn
	anyUploadOnly := false
	for _, j := range s.jobs {
		anyUploadOnly = anyUploadOnly || uploadOnly(j) && !j.Stopped // a stopped job is not held
	}
	if s.serverScoring && anyUploadOnly && s.site == siteUnknown {
		return UploadOnlySiteHeld
	}
	for _, j := range s.jobs {
		switch {
		case j.Stopped:
			continue
		case uploadOnly(j) && !offer && s.serverScoring:
			return UploadOnlySiteOff
		case uploadOnly(j) && !offer:
			return UploadOnlyOff
		case j.Verifying:
			return "Waiting for combat log verification. The local file is kept."
		case j.RetryAfter.After(s.now) && !j.RawDone && j.Failures == 0 && j.PackFailures == 0:
			return "Combat log is still being written. Wait until it has been quiet for five minutes."
		case j.RetryAfter.After(s.now):
			return "Waiting to retry the combat log upload. The local file is kept."
		default:
			return "Waiting for the combat log to be quiet for five minutes."
		}
	}
	if len(s.jobs) > 0 {
		return "This upload has stopped; local files are kept."
	}
	return toggleLinked
}

// r7Derive is the reference line: the precedence, highest first, over live
// state and the event notice when it is active.
func r7Derive(s r7Snap, noticeActive, progressCurrent bool) (string, string) {
	switch {
	case !s.linked && s.linkNotice != "":
		return s.linkNotice, "relink"
	case !s.enabled:
		return "Uploads are off. Local combat logs are kept.", "off"
	case !s.linked:
		return r5LinkLine, "unlinked"
	case s.now.Before(s.quotaUntil):
		return QuotaNotice, "quota"
	case s.activeID != "" && s.progress != "" && progressCurrent:
		return s.progress, "progress"
	case noticeActive:
		return s.notice.text, "notice"
	}
	return r7QueueLine(s), "queue"
}

// r7Shadow follows the event notice: a notice is active only while its link
// generation and the queue line it was recorded against are current, and
// once inactive it never shows again.
type r7Shadow struct {
	cur  statusNotice
	dead bool
}

// r7Progress follows the running transfer's progress: it is current only
// under the link generation it was first seen in (a link change ends it).
type r7Progress struct {
	key string
	gen uint64
}

func (p *r7Progress) current(s r7Snap) bool {
	key := s.activeID + "\x00" + s.progress
	if s.activeID == "" || s.progress == "" {
		*p = r7Progress{}
		return false
	}
	if key != p.key {
		*p = r7Progress{key: key, gen: s.gen}
	}
	return p.gen == s.gen
}

func (sh *r7Shadow) active(s r7Snap) bool {
	if s.notice != sh.cur {
		*sh = r7Shadow{cur: s.notice}
	}
	if sh.cur.text == "" || sh.dead {
		return false
	}
	if sh.cur.gen != s.gen || sh.cur.basis != r7QueueLine(s) {
		sh.dead = true
		return false
	}
	return true
}

// Seeded random event sequences: after every step Status().Message equals
// the reference line. R7_SEED reruns one seed; the seed is in every failure.
func TestStatusR7Property(t *testing.T) {
	steps, perSeed := 10000, 250
	if r7Race {
		steps = 2000 // five race runs in the gates: 10000
	}
	base := time.Now().UnixNano()
	r7Rows = map[string]int{}
	if v := os.Getenv("R7_SEED"); v != "" {
		fmt.Sscan(v, &base)
		steps = perSeed
	}
	for done, i := 0, int64(0); done < steps; done, i = done+perSeed, i+1 {
		seed := base + i
		r7Run(t, seed, perSeed)
		if t.Failed() {
			return
		}
	}
	t.Logf("steps=%d base seed=%d rows hit: %v", steps, base, r7Rows)
	// The run must reach every row, see stale notices dropped, and see a
	// relink land while a transfer is held in its send (relink-mid-transfer;
	// required in the 10,000-step run only: a 2,000-step race run reaches it
	// about once, and TestStatusR7bProgressEndsAtLinkChange pins it anyway).
	for _, row := range []string{"quota", "relink", "off", "unlinked", "progress", "notice", "queue", "notice-dropped", "relink-mid-transfer"} {
		if row == "relink-mid-transfer" && r7Race {
			continue
		}
		if r7Rows[row] == 0 && os.Getenv("R7_SEED") == "" {
			t.Errorf("row %s never reached in %d steps", row, steps)
		}
	}
}

// r7Rows counts the reference rows the property run reached.
var r7Rows map[string]int

func r7Run(t *testing.T, seed int64, steps int) {
	rng := rand.New(rand.NewSource(seed))
	x := &r7Transport{siteTransport: newSiteTransport(true), release: make(chan struct{}, 1)}
	dir := t.TempDir()
	m, err := newManager(dir, x, true)
	if err != nil {
		t.Fatalf("seed %d: %v", seed, err)
	}
	defer m.Close()
	m.retryBase = time.Hour
	clock := time.Now()
	m.now = func() time.Time { return clock }
	setClock := func(at time.Time) {
		m.mu.Lock()
		clock = at
		m.mu.Unlock()
	}
	m.Start()
	var shadow r7Shadow
	var prog r7Progress
	var history []string
	logs := 0
	newLog := func(quiet bool) string {
		logs++
		path := filepath.Join(dir, fmt.Sprintf("log-%d", logs), "WoWCombatLog.txt")
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		_ = os.WriteFile(path, []byte(fmt.Sprintf("synthetic r7 log %d %d\n", seed, logs)), 0o600)
		at := time.Now()
		if quiet {
			at = at.Add(-2 * QuietPeriod)
		}
		_ = os.Chtimes(path, at, at)
		return path
	}
	enqueue := func(uploadOnlyJob, quiet bool) {
		b, err := os.ReadFile(newLog(quiet))
		if err != nil {
			t.Fatal(err)
		}
		scored, found := foundInput(t, b)
		in := scored
		if uploadOnlyJob {
			in = found
		}
		at := time.Now()
		if quiet {
			at = at.Add(-2 * QuietPeriod)
		}
		_ = os.Chtimes(in.Path, at, at)
		_ = m.Enqueue(in)
	}
	identity := func(role string, site siteSwitch) Identity {
		v := Identity{Role: role, IsOfficer: role == "officer"}
		v.ServerScoring, v.ServerScoringOff = site == siteOn, site == siteOff
		return v
	}
	events := []struct {
		name string
		do   func()
	}{
		{"enqueue-scored-quiet", func() { enqueue(false, true) }},
		{"enqueue-scored-busy", func() { enqueue(false, false) }},
		{"enqueue-upload-only", func() { enqueue(true, rng.Intn(2) == 0) }},
		{"me-on", func() { x.answer(identity("officer", siteOn)) }},
		{"me-off", func() { x.answer(identity("officer", siteOff)) }},
		{"me-unknown", func() { x.answer(identity("officer", siteUnknown)) }},
		{"me-member", func() { x.answer(identity("member", siteOn)) }},
		{"me-fail", func() { x.set(true, errors.New("synthetic network failure")) }},
		{"me-blocked", func() { x.set(true, &Refusal{Status: 403, Code: "blocked"}) }},
		{"me-quota", func() { x.set(true, &Refusal{Status: 429, Code: "quota_exceeded"}) }},
		{"raw-ok", func() { var e error; x.rawErr.Store(&e) }},
		{"raw-fail", func() { e := error(errors.New("synthetic raw failure")); x.rawErr.Store(&e) }},
		{"raw-refused", func() { e := error(&Refusal{Status: 400, Code: "bad_request"}); x.rawErr.Store(&e) }},
		// The next send blocks after reporting progress; a quiet scored job is
		// queued so a transfer can start. Releases are rarer, so relinks and
		// other events land while it runs.
		{"raw-block", func() { x.blockNext.Store(true); enqueue(false, true); m.Wake() }},
		{"raw-release", func() {
			if rng.Intn(3) != 0 {
				return
			}
			select {
			case x.release <- struct{}{}:
			default:
			}
		}},
		{"wake", func() { m.Wake() }},
		{"retry", func() { setClock(clock.Add(MeRefreshInterval + time.Second)); _ = m.Retry() }},
		{"officer", func() { _, _ = m.Officer(context.Background()) }},
		{"unlink", func() { m.mu.Lock(); x.testTransport.linked = false; m.mu.Unlock() }},
		{"unlink-notice", func() {
			m.mu.Lock()
			x.testTransport.linked, x.linkNotice = false, "This PC needs to be linked again"
			m.mu.Unlock()
		}},
		{"relink", func() {
			m.mu.Lock()
			x.testTransport.linked, x.linkNotice = true, ""
			x.gen.Add(1)
			if x.blocked.Load() {
				r7Rows["relink-mid-transfer"]++
			}
			m.mu.Unlock()
		}},
		{"disable", func() { _ = m.SetEnabled(false) }},
		{"enable", func() { _ = m.SetEnabled(true) }},
		{"time-minute", func() { setClock(clock.Add(time.Minute)) }},
		{"time-hours", func() { setClock(clock.Add(QuotaBackoff + time.Hour)) }},
	}
	for step := 0; step < steps; step++ {
		e := events[rng.Intn(len(events))]
		history = append(history, e.name)
		e.do()
		if rng.Intn(3) != 0 {
			r7Quiesce(m, x)
		}
		var got Status
		var snap, after r7Snap
		for try := 0; ; try++ {
			snap = r7Take(m, x)
			got = m.Status()
			if after = r7Take(m, x); snap.same(after) || try > 200 {
				break
			}
		}
		wasDead := shadow.dead
		current := prog.current(snap)
		want, row := r7Derive(snap, shadow.active(snap), current)
		r7Rows[row]++
		if shadow.dead && !wasDead {
			r7Rows["notice-dropped"]++
		}
		if after.notice != shadow.cur {
			// Cleared by Status (a stale notice is dropped for good): a
			// notice seen later is a new event, even with the same text.
			shadow = r7Shadow{cur: after.notice}
		}
		if got.Message != want {
			t.Fatalf("seed %d step %d (rerun: R7_SEED=%d): line %q, want %q\nnotice %+v\nevents %s",
				seed, step, seed, got.Message, want, snap.notice, strings.Join(history, " "))
		}
		if strings.Contains(got.Message, "being written") && got.Pending == 0 {
			t.Fatalf("seed %d step %d: waiting line with an empty queue", seed, step)
		}
	}
}

// r7Quiesce waits until the worker has no kick queued and no pass running,
// or its pass is held in a blocked raw send.
func r7Quiesce(m *Manager, x *r7Transport) {
	deadline := time.Now().Add(3 * time.Second)
	for idle := 0; idle < 3 && time.Now().Before(deadline); {
		m.mu.Lock()
		busy := (m.status.Busy || len(m.kick) > 0) && !x.blocked.Load()
		m.mu.Unlock()
		if busy {
			idle = 0
		} else {
			idle++
		}
		time.Sleep(200 * time.Microsecond)
	}
}
