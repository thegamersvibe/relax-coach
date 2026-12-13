package upload

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Every exit of a worker wake settles the status line through one function.
// The exits are enumerated from the source so a new exit without it fails.
func TestStatusR5EveryExitSettles(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "manager.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var body *ast.BlockStmt
	ast.Inspect(file, func(n ast.Node) bool {
		if fn, ok := n.(*ast.FuncDecl); ok && fn.Name.Name == "loop" && fn.Recv != nil {
			for _, s := range fn.Body.List {
				if f, ok := s.(*ast.ForStmt); ok && f.Cond == nil {
					body = f.Body
				}
			}
		}
		return true
	})
	if body == nil {
		t.Fatal("worker loop not found")
	}
	settles := func(list []ast.Stmt, i int) bool {
		if i < 2 {
			return false
		}
		call := func(s ast.Stmt, name string) bool {
			e, ok := s.(*ast.ExprStmt)
			if !ok {
				return false
			}
			c, ok := e.X.(*ast.CallExpr)
			if !ok {
				return false
			}
			sel, ok := c.Fun.(*ast.SelectorExpr)
			return ok && sel.Sel.Name == name
		}
		return call(list[i-2], "settleLineLocked") && call(list[i-1], "Unlock")
	}
	var exits []string
	var walk func(n ast.Node, locked bool)
	walk = func(n ast.Node, locked bool) {
		ast.Inspect(n, func(c ast.Node) bool {
			switch v := c.(type) {
			case *ast.FuncLit, *ast.ForStmt, *ast.RangeStmt:
				return false // their returns and continues are not the wake's
			case *ast.SelectStmt:
				return false // the wait before the wake takes the lock
			case *ast.BlockStmt:
				for i, s := range v.List {
					switch b := s.(type) {
					case *ast.BranchStmt:
						if b.Tok == token.CONTINUE {
							exits = append(exits, fset.Position(b.Pos()).String())
							if !settles(v.List, i) {
								t.Errorf("exit without settleLineLocked: %s", fset.Position(b.Pos()))
							}
						}
					case *ast.ReturnStmt:
						exits = append(exits, fset.Position(b.Pos()).String())
						if !settles(v.List, i) {
							t.Errorf("exit without settleLineLocked: %s", fset.Position(b.Pos()))
						}
					}
				}
			}
			return true
		})
	}
	walk(body, true)
	exits = append(exits, fset.Position(body.Rbrace).String()+" (end of wake)")
	if !settles(body.List, len(body.List)) {
		t.Errorf("the wake's last exit does not settle")
	}
	for _, e := range exits {
		t.Log("exit", e)
	}
	// The STATE exit table lists these; a new exit must be added there and
	// walked below.
	if len(exits) != 16 {
		t.Fatalf("exits=%d, the exit table lists 16", len(exits))
	}
}

// r5ExitTransport scripts one hook per /me (nil skips), records the line the
// previous wake left at the start of each /me, and can fail the raw send or
// change the link generation.
type r5ExitTransport struct {
	*siteTransport
	m      *Manager
	mu     sync.Mutex
	hooks  []func()
	lines  []string
	rawErr error
	gen    atomic.Uint64
}

func (x *r5ExitTransport) linkGeneration() uint64 { return x.gen.Load() }

func (x *r5ExitTransport) Me(ctx context.Context) (Identity, error) {
	if x.m != nil {
		x.m.mu.Lock()
		line := x.m.status.Message
		x.m.mu.Unlock()
		x.mu.Lock()
		x.lines = append(x.lines, line)
		x.mu.Unlock()
	}
	x.mu.Lock()
	var fn func()
	if len(x.hooks) > 0 {
		fn, x.hooks = x.hooks[0], x.hooks[1:]
	}
	x.mu.Unlock()
	if fn != nil {
		fn()
	}
	return x.siteTransport.Me(ctx)
}

func (x *r5ExitTransport) UploadRaw(ctx context.Context, in RawInput) error {
	x.mu.Lock()
	e := x.rawErr
	x.mu.Unlock()
	if e != nil {
		x.add("raw")
		return e
	}
	return x.siteTransport.UploadRaw(ctx, in)
}

func (x *r5ExitTransport) script(hooks ...func()) {
	x.mu.Lock()
	x.hooks = hooks
	x.lines = nil
	x.mu.Unlock()
}

func (x *r5ExitTransport) line(i int) string {
	x.mu.Lock()
	defer x.mu.Unlock()
	if i >= len(x.lines) {
		return "<no /me>"
	}
	return x.lines[i]
}

func r5ExitManager(t *testing.T) (*Manager, *r5ExitTransport) {
	t.Helper()
	x := &r5ExitTransport{siteTransport: newSiteTransport(true)}
	m, err := newManager(t.TempDir(), x, true)
	if err != nil {
		t.Fatal(err)
	}
	m.retryBase = time.Hour
	x.m = m
	t.Cleanup(m.Close)
	return m, x
}

func r5Line(m *Manager) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status.Message
}

func r5BreakSaves(t *testing.T, m *Manager) func() {
	t.Helper()
	bad := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(bad, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	original := m.dir
	m.dir = bad
	m.mu.Unlock()
	return func() { m.mu.Lock(); m.dir = original; m.mu.Unlock() }
}

// r5KeepsAcrossQuotaWake repairs saves, closes the quota gate and wakes the
// worker. The gate's exit may keep a line only if the exit before it settled
// that line against the same queue, so a skipped settle rewrites it. The
// kick channel holds one: the second drain returns after the first wake ran.
func r5KeepsAcrossQuotaWake(t *testing.T, m *Manager, restore func(), want string) {
	t.Helper()
	// Close the gate in memory before saves work again: a wake left in the
	// kick buffer must not run a pass in between.
	// A pass in flight (Busy, set in the wake's first lock hold) has passed
	// the gate already: wait it out under the lock.
	deadline := time.Now().Add(3 * time.Second)
	m.mu.Lock()
	for m.status.Busy {
		m.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatal("pass did not finish")
		}
		time.Sleep(time.Millisecond)
		m.mu.Lock()
	}
	m.state.QuotaUntil = time.Now().Add(time.Hour)
	m.mu.Unlock()
	restore()
	workerDrained(t, m)
	workerDrained(t, m)
	if got := r5Line(m); got != want {
		t.Fatalf("line after the quota gate's wake: %q, want %q", got, want)
	}
}

func r5Queue(t *testing.T, m *Manager, in RawInput) {
	t.Helper()
	if err := m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
}

func r5Settled(t *testing.T, m *Manager, line string) {
	t.Helper()
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role != "" && s.Message == line })
	workerDrained(t, m)
}

// One subtest per exit (STATE exit table). Each starts from a line the exit
// must not leave (a stale line, or an event it must keep across a refresh
// with nothing changed) and asserts the line the exit leaves.
func TestStatusR5ExitWalk(t *testing.T) {
	const saveErr = "Could not save upload settings. Local files are kept."
	const quiet = "Waiting for the combat log to be quiet for five minutes."
	later := func(n int) time.Time { return time.Now().Add(time.Duration(n) * (MeRefreshInterval + time.Second)) }

	t.Run("E01-idle-wake", func(t *testing.T) {
		m, _ := r5ExitManager(t)
		if _, err := m.Officer(context.Background()); err != nil {
			t.Fatal(err)
		}
		// The constructor's line is stale once the role is known.
		m.Start()
		workerDrained(t, m)
		if got := m.Status(); got.Message != toggleLinked {
			t.Fatalf("idle wake left %q", got.Message)
		}
	})
	t.Run("E02-held-cooldown", func(t *testing.T) {
		m, x := r5ExitManager(t)
		if _, err := m.Officer(context.Background()); err != nil {
			t.Fatal(err)
		}
		_, in := foundInput(t, []byte("synthetic r5 exit held\n"))
		r5Queue(t, m, in)
		x.answer(unknownSite)
		r5Settled(t, m, UploadOnlySiteHeld)
		r5Progress(t, m)
		m.Wake()
		workerDrained(t, m)
		if got := r5Line(m); got != UploadOnlySiteHeld || strings.Count(x.seen(), "me") != 2 {
			t.Fatalf("held cooldown left %q calls=%s", got, x.seen())
		}
	})
	t.Run("E03-quota-gate", func(t *testing.T) {
		m, x := r5ExitManager(t)
		r5Queue(t, m, rawInput(t, []byte("synthetic r5 exit quota gate\n")))
		m.mu.Lock()
		s := m.state
		s.QuotaUntil = time.Now().Add(time.Hour)
		err := m.saveLocked(s)
		m.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		r5Progress(t, m)
		m.Start()
		workerDrained(t, m)
		if got := r5Line(m); got != quiet || m.Status().Message != QuotaNotice || strings.Contains(x.seen(), "me") {
			t.Fatalf("quota gate left %q status=%+v calls=%s", got, m.Status(), x.seen())
		}
	})
	t.Run("E04-closed", func(t *testing.T) {
		m, x := r5ExitManager(t)
		r5Settled(t, m, toggleLinked)
		r5Progress(t, m)
		x.script(func() { go m.Close(); <-m.ctx.Done() })
		m.mu.Lock()
		m.now = func() time.Time { return later(1) }
		m.mu.Unlock()
		if err := m.Retry(); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		if got := r5Line(m); got != toggleLinked {
			t.Fatalf("closing pass left %q", got)
		}
	})
	t.Run("E05-disabled-during-pass", func(t *testing.T) {
		m, x := r5ExitManager(t)
		r5Settled(t, m, toggleLinked)
		// A stale line written during /me (before the pass's own mark), then
		// a disable without SetEnabled's wake: the next wake would settle the
		// line too, so this checks the line the disabled exit itself leaves.
		// No kick may be left over: a later wake (E01) would settle the line
		// and hide what the disabled exit left.
		for deadline := time.Now().Add(3 * time.Second); len(m.kick) > 0; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("worker kept a kick")
			}
		}
		time.Sleep(20 * time.Millisecond)
		m.mu.Lock() // the wake that took the last kick has finished
		m.mu.Unlock()
		x.script(func() {
			r5Progress(t, m)
			m.mu.Lock()
			s := m.state
			off := false
			s.Enabled = &off
			err := m.saveLocked(s)
			m.mu.Unlock()
			if err != nil {
				t.Error(err)
			}
		})
		// Busy clears and the exit settles under one lock hold.
		recoveryRefresh(t, m, x.siteTransport, later(1))
		if got := r5Line(m); got != toggleLinked || m.Status().Enabled {
			t.Fatalf("disabled pass left %q", got)
		}
	})
	t.Run("E06-relinked", func(t *testing.T) {
		m, x := r5ExitManager(t)
		r5Settled(t, m, toggleLinked)
		r5Progress(t, m)
		x.script(func() { x.gen.Add(1) }, nil)
		recoveryRefresh(t, m, x.siteTransport, later(1))
		waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Count(x.seen(), "me") >= 3 })
		// Line 1 is what the relinked pass left before the next /me.
		if got := x.line(1); got != toggleLinked {
			t.Fatalf("relinked pass left %q", got)
		}
	})
	// queueOnSite with the scripted transport: Officer's answer (site on) is
	// kept, so the worker selects the upload-only job.
	onSite := func(t *testing.T) (*Manager, *r5ExitTransport) {
		m, x := r5ExitManager(t)
		if _, err := m.Officer(context.Background()); err != nil {
			t.Fatal(err)
		}
		_, found := foundInput(t, []byte("synthetic r5 exit on site\n"))
		r5Queue(t, m, found)
		return m, x
	}
	t.Run("E07-removal-save-error", func(t *testing.T) {
		m, x := onSite(t)
		restore := r5BreakSaves(t, m)
		defer restore()
		x.set(false, nil)
		m.Start()
		s := waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(x.seen(), "me") })
		workerDrained(t, m)
		if s = m.Status(); s.Message != saveErr || s.Pending != 1 {
			t.Fatalf("removal save error: %+v", s)
		}
		r5KeepsAcrossQuotaWake(t, m, restore, saveErr)
	})
	t.Run("E08-off-removal", func(t *testing.T) {
		m, x := onSite(t)
		x.set(false, nil)
		m.Start()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 && strings.Contains(x.seen(), "me") })
		workerDrained(t, m)
		// The removal's own line stays while the queue it left is unchanged.
		s := recoveryRefresh(t, m, x.siteTransport, later(1))
		if s.Message != UploadOnlySiteOffRemoved || s.Pending != 0 {
			t.Fatalf("removal line after refresh: %+v", s)
		}
	})
	restores := map[*Manager]func(){}
	demoted := func(t *testing.T, breakSave bool) (*Manager, *r5ExitTransport) {
		m, x := onSite(t)
		if breakSave {
			restore := r5BreakSaves(t, m)
			t.Cleanup(restore)
			restores[m] = restore
		}
		x.answer(Identity{Role: "member", ServerScoring: true})
		m.Start()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(x.seen(), "me") })
		workerDrained(t, m)
		return m, x
	}
	t.Run("E09-refusal-save-error", func(t *testing.T) {
		m, x := demoted(t, true)
		if s := m.Status(); s.Message != saveErr || s.Pending != 1 || strings.Contains(x.seen(), "raw") {
			t.Fatalf("refusal save error: %+v", s)
		}
		r5KeepsAcrossQuotaWake(t, m, restores[m], saveErr)
	})
	t.Run("E10-demotion", func(t *testing.T) {
		m, x := demoted(t, false)
		s := m.Status()
		if s.Message != UploadOnlyOfficersOnly || s.Pending != 0 || strings.Contains(x.seen(), "raw") {
			t.Fatalf("demotion: %+v calls=%s", s, x.seen())
		}
		if s = recoveryRefresh(t, m, x.siteTransport, later(1)); s.Message != UploadOnlyOfficersOnly {
			t.Fatalf("demotion line after refresh: %+v", s)
		}
	})
	t.Run("E11-refresh-only", func(t *testing.T) {
		m, x := r5ExitManager(t)
		if _, err := m.Officer(context.Background()); err != nil {
			t.Fatal(err)
		}
		_, in := foundInput(t, []byte("synthetic r5 exit refresh\n"))
		at := time.Now()
		if err := os.Chtimes(in.Path, at, at); err != nil {
			t.Fatal(err)
		}
		r5Queue(t, m, in)
		r5Settled(t, m, errSourceBusy.Error())
		x.set(false, nil)
		s := recoveryRefresh(t, m, x.siteTransport, later(1))
		workerDrained(t, m)
		if s = m.Status(); s.Message != toggleLinked || s.Pending != 0 {
			t.Fatalf("refresh-only removal: %+v", s)
		}
	})
	t.Run("E12-quota-exceeded", func(t *testing.T) {
		m, x := r5ExitManager(t)
		quota := &Refusal{Status: 429, Code: "quota_exceeded"}
		x.rawErr = quota
		r5Queue(t, m, rawInput(t, []byte("synthetic r5 exit quota\n")))
		m.Start()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(x.seen(), "raw") })
		workerDrained(t, m)
		if got := r5Line(m); got != quota.Error() || m.Status().Message != QuotaNotice {
			t.Fatalf("quota exceeded left %q status=%+v", got, m.Status())
		}
		// The quota gate's wake (mayKeep) keeps the line only if this exit
		// settled it.
		workerDrained(t, m)
		workerDrained(t, m)
		if got := r5Line(m); got != quota.Error() {
			t.Fatalf("quota line after the gate's wake: %q", got)
		}
	})
	// E13 (pack retry) is not walked here: see STATE.
	t.Run("E14-quiet-wait", func(t *testing.T) {
		m, x := r5ExitManager(t)
		if _, err := m.Officer(context.Background()); err != nil {
			t.Fatal(err)
		}
		_, in := foundInput(t, []byte("synthetic r5 exit quiet\n"))
		at := time.Now()
		if err := os.Chtimes(in.Path, at, at); err != nil {
			t.Fatal(err)
		}
		r5Queue(t, m, in)
		r5Settled(t, m, errSourceBusy.Error())
		if s := recoveryRefresh(t, m, x.siteTransport, later(1)); s.Message != errSourceBusy.Error() || s.Pending != 1 {
			t.Fatalf("quiet wait after refresh: %+v", s)
		}
	})
	t.Run("E15-failed-job-stop", func(t *testing.T) {
		m, x := r5ExitManager(t)
		refusal := &Refusal{Status: 400, Code: "bad_request"}
		x.rawErr = refusal
		r5Queue(t, m, rawInput(t, []byte("synthetic r5 exit stop\n")))
		want := refusal.Error() + " This upload has stopped; local files are kept."
		r5Settled(t, m, want)
		if s := recoveryRefresh(t, m, x.siteTransport, later(1)); s.Message != want {
			t.Fatalf("stopped job line after refresh: %+v", s)
		}
	})
	// The quiet wait's own line is the queue's line, so a skipped settle only
	// shows when that exit writes something else: a failed save.
	t.Run("E14-quiet-wait-save-error", func(t *testing.T) {
		m, x := r5ExitManager(t)
		if _, err := m.Officer(context.Background()); err != nil {
			t.Fatal(err)
		}
		_, in := foundInput(t, []byte("synthetic r5 exit quiet save\n"))
		at := time.Now()
		if err := os.Chtimes(in.Path, at, at); err != nil {
			t.Fatal(err)
		}
		r5Queue(t, m, in)
		restore := r5BreakSaves(t, m)
		defer restore()
		m.Start()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(x.seen(), "me") && s.Message == saveErr })
		r5KeepsAcrossQuotaWake(t, m, restore, saveErr)
	})
	t.Run("E15-failed-job-stop-gate-wake", func(t *testing.T) {
		m, x := r5ExitManager(t)
		refusal := &Refusal{Status: 400, Code: "bad_request"}
		x.rawErr = refusal
		r5Queue(t, m, rawInput(t, []byte("synthetic r5 exit stop gate\n")))
		want := refusal.Error() + " This upload has stopped; local files are kept."
		m.Start()
		waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(x.seen(), "raw") && s.Message == want })
		r5KeepsAcrossQuotaWake(t, m, func() {}, want)
	})
	t.Run("E16-tail", func(t *testing.T) {
		t.Run("success", func(t *testing.T) {
			m, x := r5ExitManager(t)
			r5Queue(t, m, rawInput(t, []byte("synthetic r5 exit success\n")))
			r5Settled(t, m, r5Uploaded)
			if s := recoveryRefresh(t, m, x.siteTransport, later(1)); s.Message != r5Uploaded || s.Pending != 0 {
				t.Fatalf("completion after refresh: %+v", s)
			}
		})
		t.Run("error", func(t *testing.T) {
			m, x := r5ExitManager(t)
			unavailable := &Refusal{Status: 503, Code: "unavailable"}
			x.rawErr = unavailable
			r5Queue(t, m, rawInput(t, []byte("synthetic r5 exit error\n")))
			m.Start()
			// No extra kicks: each would send again (three failures stop it).
			s := waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(x.seen(), "raw") })
			if s.Message != unavailable.Error() || s.Pending != 1 {
				t.Fatalf("tail error: %+v", s)
			}
		})
		t.Run("recovered", func(t *testing.T) {
			m, x := r5ExitManager(t)
			blocked := &Refusal{Status: 403, Code: "blocked"}
			x.set(true, blocked)
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == blocked.Error() })
			x.set(true, nil)
			// A full pass (role unknown) recovers to the queue's line.
			if s := recoveryRefresh(t, m, x.siteTransport, later(1)); s.Message != toggleLinked {
				t.Fatalf("recovered tail: %+v", s)
			}
		})
	})
}
