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
	"strconv"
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
		if line, ok := row.line(m, statusView{linked: m.transport.Linked()}); ok {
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
	report     atomic.Pointer[func(FinishProgress)] // the held send's progress callback
	reportGen  atomic.Uint64                        // the link generation it reported under
	blockSeq   atomic.Uint64                        // held sends so far: the held transfer's id
	jobPasses  atomic.Uint64                        // /me asks made by a worker pass that took a job
	meOK       atomic.Uint64                        // answered /me asks (the worker's or Officer's)
	enables    atomic.Uint64                        // off->on enable switches so far (the enable event)
	// The newest worker request (a pass's /me or send) as it went out: the
	// link generation and enable count it went out under. A retry deadline is
	// an output of the pass whose request failed, so it belongs to these.
	reqGen, reqEnables atomic.Uint64
}

// r8OfficerKey marks Officer's /me in the property test: not a worker request.
type r8OfficerKey struct{}

func (x *r7Transport) workerRequest(ctx context.Context) {
	if ctx.Value(r8OfficerKey{}) == nil {
		x.reqGen.Store(x.gen.Load())
		x.reqEnables.Store(x.enables.Load())
	}
}

// Me counts the observations the reference's clear rule needs: a pass that
// took a job (its context carries the transfer's progress callback) and an
// answered /me.
func (x *r7Transport) Me(ctx context.Context) (Identity, error) {
	x.workerRequest(ctx)
	if ctx.Value(finishProgressKey{}) != nil {
		x.jobPasses.Add(1)
	}
	id, err := x.siteTransport.Me(ctx)
	if err == nil {
		x.meOK.Add(1)
	}
	return id, err
}

func (x *r7Transport) UploadNight(ctx context.Context, n NightFile) (NightResult, error) {
	x.workerRequest(ctx)
	return x.siteTransport.UploadNight(ctx, n)
}

func (x *r7Transport) linkGeneration() uint64 { return x.gen.Load() }
func (x *r7Transport) LinkNotice() string     { return x.linkNotice }
func (x *r7Transport) UploadRaw(ctx context.Context, in RawInput) error {
	x.workerRequest(ctx)
	if x.blockNext.CompareAndSwap(true, false) {
		if report, ok := ctx.Value(finishProgressKey{}).(func(FinishProgress)); ok {
			report(FinishProgress{VerifiedParts: 1, TotalParts: 2})
			x.report.Store(&report)
			x.reportGen.Store(x.gen.Load())
			x.blockSeq.Add(1)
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
	retryAt       time.Time // the worker's retry backoff deadline
	retrySeq      uint64    // which deadline it is (a re-set equal deadline is a new one)
	blockSeq      uint64    // the held transfer's id (test transport)
	enables       uint64    // off->on enable switches so far (test transport)
	reqGen        uint64    // the newest worker request's link generation (test transport)
	reqEnables    uint64    // and the enable count it went out under
	busy          bool      // a worker pass is running
	// Set by the reference, not read from production:
	epoch        uint64 // enablement epochs the reference has seen (disable->enable)
	retryCurrent bool   // the retry deadline was first seen under this gen and epoch
}

// r8Retry follows the worker's retry deadline (design page, row 7). The
// deadline is an async output of the pass that produced it, so it carries the
// link generation and enablement of that pass's request, not of the moment the
// reference first sees it: a relink or a re-enable landing between the request
// and the reference's look still ends it.
type r8Retry struct {
	at         time.Time
	seq        uint64
	gen, epoch uint64 // the producing request's link generation; the epoch first seen
	enables    uint64 // the producing request's enable count
}

func (r *r8Retry) current(s r7Snap) bool {
	if s.retryAt.IsZero() {
		*r = r8Retry{}
		return false
	}
	if !s.retryAt.Equal(r.at) || s.retrySeq != r.seq {
		*r = r8Retry{at: s.retryAt, seq: s.retrySeq, gen: s.reqGen, epoch: s.epoch, enables: s.reqEnables}
	}
	return r.gen == s.gen && r.epoch == s.epoch && r.enables == s.enables
}

func r7Take(m *Manager, x *r7Transport) r7Snap {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.linkLocked()
	return r7TakeLocked(m, x)
}

// r8SiteLearnMovedBasis: the site answer changed between the two looks, and the
// queue line under the new answer, with the job list of either look, is off
// the notice's basis (C2 at the learn).
func r8SiteLearnMovedBasis(prev, now r7Snap, basis string) bool {
	if prev.site == now.site {
		return false
	}
	for _, jobs := range [][]queued{prev.jobs, now.jobs} {
		s := now
		s.jobs = jobs
		if r7QueueLine(s) != basis {
			return true
		}
	}
	return false
}

// r7TakeLocked is r7Take for a caller already holding the manager's lock.
func r7TakeLocked(m *Manager, x *r7Transport) r7Snap {
	return r7Snap{
		jobs: append([]queued(nil), m.state.Jobs...), site: m.site, serverScoring: m.serverScoring,
		enabled: m.enabledLocked(), linked: m.transport.Linked(), linkNotice: x.linkNotice,
		quotaUntil: m.state.QuotaUntil, now: m.now(), activeID: m.activeID, progress: m.progress,
		notice: m.notice, gen: x.gen.Load(), revision: m.status.Revision, retryAt: m.retryAt, retrySeq: m.retrySeq,
		blockSeq: x.blockSeq.Load(), busy: m.status.Busy,
		enables: x.enables.Load(), reqGen: x.reqGen.Load(), reqEnables: x.reqEnables.Load(),
	}
}

func (s r7Snap) same(o r7Snap) bool {
	return s.revision == o.revision && s.site == o.site && s.enabled == o.enabled && s.linked == o.linked &&
		s.linkNotice == o.linkNotice && s.quotaUntil.Equal(o.quotaUntil) && s.now.Equal(o.now) &&
		s.activeID == o.activeID && s.progress == o.progress && s.gen == o.gen && len(s.jobs) == len(o.jobs) &&
		s.retryAt.Equal(o.retryAt) && s.retrySeq == o.retrySeq
}

// r8UploadOnly: the job carries a find-pass input (spec: an upload-only job).
func r8UploadOnly(j queued) bool {
	return j.Input.Found != nil || (j.RawInput != nil && j.RawInput.Found != nil)
}

// r8QueueRow is the reference "backoff" row (design page row 7): a ready
// active job and a current retry deadline. Before the deadline the line says
// when (local HH:MM); after it, until the worker starts the pass, "now".
func r8QueueRow(s r7Snap) (string, bool) {
	if !s.retryCurrent || r7QueueLine(s) != "Waiting for the combat log to be quiet for five minutes." {
		return "", false
	}
	if !s.now.Before(s.retryAt) {
		return "Retrying the upload now.", true
	}
	return "An upload attempt failed; retrying at " + s.retryAt.Local().Format("15:04") + ". The local file is kept.", true
}

// r7QueueLine is the reference queue line, written from the queue rules
// (UPLOAD.md status), independently of queueNoticeLocked. A stopped job is
// never held, never selected and never sets the line.
func r7QueueLine(s r7Snap) string {
	offer := s.serverScoring && s.site == siteOn
	anyUploadOnly := false
	for _, j := range s.jobs {
		anyUploadOnly = anyUploadOnly || r8UploadOnly(j) && !j.Stopped
	}
	if s.serverScoring && anyUploadOnly && s.site == siteUnknown {
		return UploadOnlySiteHeld
	}
	for _, j := range s.jobs {
		switch {
		case j.Stopped:
			continue
		case r8UploadOnly(j) && !offer && s.serverScoring:
			return UploadOnlySiteOff
		case r8UploadOnly(j) && !offer:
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
	if line, ok := r8QueueRow(s); ok {
		if line == "Retrying the upload now." {
			return line, "retry-now"
		}
		return line, "queue-retry"
	}
	return r7QueueLine(s), "queue"
}

// r7Shadow follows the event notice: a notice is active only while its link
// generation and the queue line it was recorded against are current, and
// once inactive it never shows again.
type r7Shadow struct {
	cur   statusNotice
	dead  bool
	epoch uint64 // the enablement epoch it was first seen in
}

// r7Progress follows the running transfer's progress: it is current only
// under the link generation it was first seen in (a link change ends it).
type r7Progress struct {
	key string
	gen uint64
}

func (p *r7Progress) current(s r7Snap) bool {
	// r8: a transfer (the running job and its held send) keeps the link
	// generation it was first seen under, even while its progress is
	// cleared: a checkpoint it reports after a link change is the old link's.
	if s.activeID == "" {
		*p = r7Progress{}
		return false
	}
	key := s.activeID + "\x00" + strconv.FormatUint(s.blockSeq, 10)
	if key != p.key {
		*p = r7Progress{key: key, gen: s.gen}
	}
	return s.progress != "" && p.gen == s.gen
}

func (sh *r7Shadow) active(s r7Snap) bool {
	if s.notice != sh.cur {
		*sh = r7Shadow{cur: s.notice, epoch: s.epoch}
	}
	if sh.cur.text == "" || sh.dead {
		return false
	}
	// C6: a refusal or stopped notice ends at disable->enable.
	if sh.epoch != s.epoch && strings.HasSuffix(sh.cur.text, "This upload has stopped; local files are kept.") {
		sh.dead = true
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
	if v := os.Getenv("R7_EVENTS"); v != "" {
		// Replays one recorded event list (the tokens a failure prints).
		r7Run(t, 0, 0, strings.Fields(v))
		return
	}
	for done, i := 0, int64(0); done < steps; done, i = done+perSeed, i+1 {
		seed := base + i
		r7Run(t, seed, perSeed, nil)
		if t.Failed() {
			return
		}
	}
	t.Logf("steps=%d base seed=%d rows hit: %v", steps, base, r7Rows)
	// The run must reach every row, see stale notices dropped, and see a
	// relink land while a transfer is held in its send, in every build (the
	// backoff-path and relink-path macros make the rare paths common).
	for _, row := range []string{"quota", "relink", "off", "unlinked", "progress", "notice", "queue", "queue-retry", "retry-now",
		"notice-dropped", "relink-mid-transfer", "late-checkpoint-after-relink", "stop-job", "replace-job"} {
		if r7Rows[row] == 0 && os.Getenv("R7_SEED") == "" {
			t.Errorf("row %s never reached in %d steps", row, steps)
		}
	}
}

// r7Rows counts the reference rows the property run reached.
var r7Rows map[string]int

// r7Run runs steps seeded random events, or replays a recorded token list.
// A token is the event name, then "#" and the event's own random picks, and a
// trailing "~" when the step waits for the worker to settle.
func r7Run(t *testing.T, seed int64, steps int, replay []string) {
	if r7Rows == nil {
		r7Rows = map[string]int{} // a replay test runs without the property test
	}
	rng := rand.New(rand.NewSource(seed))
	var picks []int // the current replayed token's picks
	var token []string
	pick := func(n int) int {
		if replay != nil {
			if len(picks) == 0 {
				return 0
			}
			v := picks[0]
			picks = picks[1:]
			return v % n
		}
		v := rng.Intn(n)
		token = append(token, fmt.Sprint(v))
		return v
	}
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
	var lastNotice statusNotice
	// basisMoved: during this step a test event's own save (under the lock)
	// left the queue line off the last seen notice's basis — C2 held at that
	// moment, even if the worker moved the line back before the next look.
	basisMoved := false
	var retry r8Retry
	epoch, prevEnabled := uint64(0), true
	var allowJob, allowMe, prevJob, prevMe uint64
	// prevSnap: the last look. A site answer that differs from it was learned
	// in between, and the learn checks C2 with the new answer against the
	// queue as it was then (some list between the two looks): the queue line
	// may have left the notice's basis there even when the next look shows
	// the old line again (a removal the answer starts comes later).
	var prevSnap r7Snap
	var history []string
	// plan: events the backoff-path macro queued; the generator takes them
	// before random picks. Each is an ordinary recorded event, so a replay
	// uses the recorded tokens, never the plan.
	var plan []string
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
		{"enqueue-upload-only", func() { enqueue(true, pick(2) == 0) }},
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
		// The held send (if any) is released now.
		{"release-held", func() {
			select {
			case x.release <- struct{}{}:
			default:
			}
		}},
		{"raw-release", func() {
			if pick(3) != 0 {
				return
			}
			select {
			case x.release <- struct{}{}:
			default:
			}
		}},
		{"wake", func() { m.Wake() }},
		{"retry", func() { setClock(clock.Add(MeRefreshInterval + time.Second)); _ = m.Retry() }},
		{"officer", func() { _, _ = m.Officer(context.WithValue(context.Background(), r8OfficerKey{}, true)) }},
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
		{"enable", func() {
			m.mu.Lock()
			off := !m.enabledLocked()
			if off {
				x.enables.Add(1) // counted before the switch: a request after it sees the new count
			}
			m.mu.Unlock()
			_ = m.SetEnabled(true)
		}},
		{"time-minute", func() { setClock(clock.Add(time.Minute)) }},
		// Macro, the backoff path: /me fails, then a ready job's pass fails, the
		// worker backs off, Officer's answered /me ends the failed-/me notice
		// (row 7), time moves inside the window, the deadline passes, then the
		// backoff timer fires.
		{"backoff-path", func() {
			if replay == nil {
				plan = append(plan, "release-held", "time-hours", "enable", "relink", "raw-ok", "me-fail", "enqueue-scored-quiet",
					"me-on", "officer", "time-minute", "time-minute", "time-minute", "time-minute",
					"deadline-pass", "time-minute", "backoff-tick")
			}
		}},
		// Macro, the relink path: a send is held after its progress, the link
		// changes under it, then the held send reports a late checkpoint.
		{"relink-path", func() {
			if replay == nil {
				plan = append(plan, "time-hours", "enable", "raw-ok", "raw-block", "relink", "late-checkpoint")
			}
		}},
		// The retry deadline passes before the worker runs (no kick).
		{"deadline-pass", func() {
			m.mu.Lock()
			at := m.retryAt
			m.mu.Unlock()
			if !at.IsZero() && clock.Before(at) {
				setClock(at.Add(time.Second))
			}
		}},
		// The worker's backoff timer fires: the clock reaches its deadline
		// and the worker takes a kick (the timer's own pass).
		{"backoff-tick", func() {
			m.mu.Lock()
			at := m.retryAt
			m.mu.Unlock()
			if !at.IsZero() && clock.Before(at) {
				setClock(at.Add(time.Second))
			}
			select {
			case m.kick <- struct{}{}:
			default:
			}
		}},
		// A job is stopped (as a terminal refusal stops one), saved.
		{"stop-job", func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			var open []int
			for i, j := range m.state.Jobs {
				if !j.Stopped && j.ID != m.activeID {
					open = append(open, i)
				}
			}
			if len(open) == 0 {
				return
			}
			s := m.state
			s.Jobs = append([]queued(nil), s.Jobs...)
			s.Jobs[open[pick(len(open))]].Stopped = true
			if m.saveLocked(s) == nil {
				r7Rows["stop-job"]++
				if lastNotice.text != "" && r7QueueLine(r7TakeLocked(m, x)) != lastNotice.basis {
					basisMoved = true
				}
			}
		}},
		// A newer result for a queued source replaces its job (and cancels
		// it when it is the running transfer).
		{"replace-job", func() {
			m.mu.Lock()
			var paths []string
			for _, j := range m.state.Jobs {
				paths = append(paths, j.Input.Path)
			}
			m.mu.Unlock()
			if len(paths) == 0 {
				return
			}
			path := paths[pick(len(paths))]
			logs++
			in := pxdInputAt(t, path, []byte(fmt.Sprintf("synthetic r8 replacement %d %d\n", seed, logs)))
			if m.Enqueue(in) == nil {
				r7Rows["replace-job"]++
			}
		}},
		// The held send reports a checkpoint again, possibly after a relink.
		{"late-checkpoint", func() {
			report := x.report.Load()
			if report == nil || !x.blocked.Load() {
				return
			}
			m.mu.Lock()
			old := m.activeID != "" && m.transportGen() != x.reportGen.Load()
			m.mu.Unlock()
			if old {
				r7Rows["late-checkpoint-after-relink"]++
			}
			(*report)(FinishProgress{VerifiedParts: 1, TotalParts: 2})
		}},
		{"time-hours", func() { setClock(clock.Add(QuotaBackoff + time.Hour)) }},
	}
	if replay != nil {
		steps = len(replay)
	}
	for step := 0; step < steps; step++ {
		var e struct {
			name string
			do   func()
		}
		// pre (replay only, "^event"): the worker settles before the event, with
		// no look in between, so a pass the previous step left running ends
		// before the event lands. Pins an interleaving a random run hits by timing.
		// kick (replay only, "event!"): the worker is woken right after the event,
		// so with "~" its pass runs between the event and the look.
		settle, fromPlan, pre, kick := false, false, false, false
		if replay != nil {
			tok := replay[step]
			settle = strings.HasSuffix(tok, "~")
			tok = strings.TrimSuffix(tok, "~")
			pre = strings.HasPrefix(tok, "^")
			tok = strings.TrimPrefix(tok, "^")
			kick = strings.HasSuffix(tok, "!")
			tok = strings.TrimSuffix(tok, "!")
			name, rest, _ := strings.Cut(tok, "#")
			picks = nil
			for _, f := range strings.Split(rest, ",") {
				if v, err := strconv.Atoi(f); err == nil {
					picks = append(picks, v)
				}
			}
			for _, c := range events {
				if c.name == name {
					e = c
				}
			}
			if e.do == nil {
				t.Fatalf("replay: unknown event %q", name)
			}
		} else if len(plan) > 0 {
			fromPlan = true
			for _, c := range events {
				if c.name == plan[0] {
					e = c
				}
			}
			plan = plan[1:]
		} else if v := rng.Intn(50); v < 4 {
			macro := "backoff-path" // 2 picks in 50
			if v >= 2 {
				macro = "relink-path" // 2 picks in 50
			}
			for _, c := range events {
				if c.name == macro {
					e = c
				}
			}
		} else {
			e = events[rng.Intn(len(events))]
		}
		token = nil
		if pre {
			r7Quiesce(m, x)
		}
		e.do()
		if kick {
			select {
			case m.kick <- struct{}{}:
			default:
			}
		}
		if replay == nil {
			settle = fromPlan || rng.Intn(3) != 0
		}
		rec := e.name
		if pre {
			rec = "^" + rec
		}
		if len(token) > 0 {
			rec += "#" + strings.Join(token, ",")
		}
		if kick {
			rec += "!"
		}
		if settle {
			rec += "~"
		}
		history = append(history, rec)
		if settle {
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
		if snap.enabled && !prevEnabled {
			epoch++
		}
		prevEnabled = snap.enabled
		snap.epoch = epoch
		snap.retryCurrent = retry.current(snap)
		// The reference's own clear rule (STATE clear-conditions table): a
		// notice may go only when its link generation changed, the queue's
		// line moved off its basis, a pass that took a job answered, or, for
		// a failed /me, a /me answered. Any other disappearance is a wiped
		// result. Counters are taken from the step before the notice was
		// first seen (lenient: a pass already under way may explain it).
		if snap.notice != lastNotice {
			if lastNotice.text != "" && !shadow.dead && snap.notice.text == "" {
				explained := snap.gen != lastNotice.gen || r7QueueLine(snap) != lastNotice.basis || basisMoved || snap.epoch != shadow.epoch ||
					r8SiteLearnMovedBasis(prevSnap, snap, lastNotice.basis) ||
					x.jobPasses.Load() > allowJob || lastNotice.meFailed && x.meOK.Load() > allowMe
				if !explained && !r8Ignored("R2") {
					t.Fatalf("seed %d step %d (rerun: R7_SEED=%d) [class R2]: notice %q cleared with no clear condition; line %q\nevents %s",
						seed, step, seed, lastNotice.text, got.Message, strings.Join(history, " "))
				}
			}
			lastNotice, allowJob, allowMe = snap.notice, x.jobPasses.Load(), x.meOK.Load()
			if snap.busy {
				// A pass already under way may be the one that ends it.
				allowJob, allowMe = prevJob, prevMe
			}
		}
		prevJob, prevMe = x.jobPasses.Load(), x.meOK.Load()
		basisMoved = false
		prevSnap = snap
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
		if os.Getenv("R8_TRACE") != "" {
			t.Logf("step %d %s row=%s line=%q want=%q notice=%+v jobs=%d", step, history[len(history)-1], row, got.Message, want, snap.notice, len(snap.jobs))
		}
		if got.Message != want && !r8Ignored(r8Class(snap, got.Message, want, row, history)) {
			t.Fatalf("seed %d step %d (rerun: R7_SEED=%d) [class %s]: line %q, want %q\nnotice %+v\nevents %s",
				seed, step, seed, r8Class(snap, got.Message, want, row, history), got.Message, want, snap.notice, strings.Join(history, " "))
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

// r8Class names the known bug a mismatch matches (r8/model-sees.log).
func r8Class(s r7Snap, got, want, row string, history []string) string {
	last := ""
	if len(history) > 0 {
		last = history[len(history)-1]
	}
	allStopped := true
	for _, j := range s.jobs {
		if r8UploadOnly(j) && !j.Stopped {
			allStopped = false
		}
	}
	switch {
	case (row == "unlinked" || row == "relink") && got == QuotaNotice:
		return "P2"
	case got != want && s.progress != "" && got == s.progress && strings.HasPrefix(last, "late-checkpoint"):
		return "R4"
	case got != want && s.progress != "" && got == s.progress:
		for _, j := range s.jobs {
			if j.ID == s.activeID && r8UploadOnly(j) {
				return "P1"
			}
		}
		return "progress-at-link-change"
	case got == UploadOnlySiteHeld && allStopped:
		return "stopped-job"
	case (row == "queue-retry" || row == "retry-now") && got == "Waiting for the combat log to be quiet for five minutes.":
		return "R1"
	}
	return "other"
}

// r8Ignored: R8_IGNORE (model-sees searches on older production only) lists
// bug classes already found, so a seed goes on to the next class.
func r8Ignored(class string) bool {
	for _, c := range strings.Split(os.Getenv("R8_IGNORE"), ",") {
		if c != "" && c == class {
			return true
		}
	}
	return false
}
