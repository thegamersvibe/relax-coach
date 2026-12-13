package upload

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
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
	seen := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || !reference[fn.Name.Name] {
			continue
		}
		seen++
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
	if seen != len(reference) {
		t.Fatalf("found %d of %d reference functions", seen, len(reference))
	}
}
