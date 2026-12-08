package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// rawErrorSource is linked and fails every read with err.
type rawErrorSource struct{ err error }

func (s rawErrorSource) Linked() bool { return true }

func (s rawErrorSource) FetchBaseline(context.Context, string) (upload.BaselineReply, error) {
	return upload.BaselineReply{}, s.err
}

// An error that is not a known code is logged as "error", never as its text,
// which can carry the site URL or the device link.
func TestHostedBaselineUnknownErrorLogsNoRawText(t *testing.T) {
	const url = "https://synthetic-site.invalid/api/companion/baseline"
	raw := errors.New(`Get "` + url + `": ` + hostedTestToken + " refused")
	for _, err := range []error{raw, fmt.Errorf("fetch: %w", raw)} {
		if got := baselineFailure(err); got != "error" {
			t.Fatalf("baselineFailure = %q", got)
		}
	}
	logs := captureLog(t)
	dir, good := goodCache(t)
	status := refreshHostedBaseline(context.Background(), rawErrorSource{raw}, dir, time.Second)
	if status != "" || !bytes.Equal(cacheBytes(t, dir), good) {
		t.Fatalf("status %q; cache kept=%v", status, bytes.Equal(cacheBytes(t, dir), good))
	}
	if !strings.Contains(logs.String(), "hosted baseline: kept the cached copy (error)") {
		t.Fatalf("log %q", logs.String())
	}
	for _, secret := range []string{url, "synthetic-site.invalid", hostedTestToken, "Get "} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("log holds %q: %q", secret, logs.String())
		}
	}
}

// The status line names the refused version only when it has the snapshot
// version shape; anything else from the download is shown as unknown.
func TestHostedBaselineRefusedStatusShowsOnlyAVersionShape(t *testing.T) {
	captureLog(t)
	for version, want := range map[string]string{
		"2026-12-08.1":             "baseline 2026-12-08.1 refused",
		"2026-12-08.123456789":     "baseline 2026-12-08.123456789 refused",
		"2026-12-08.0":             "baseline (unknown version) refused",
		"2026-12-08.1234567890":    "baseline (unknown version) refused",
		"2026-12-08":               "baseline (unknown version) refused",
		"2026-12-08.1 open a link": "baseline (unknown version) refused",
		"2026-12-08.1\\nforged":    "baseline (unknown version) refused",
		"https://site.invalid/x":   "baseline (unknown version) refused",
		"":                         "baseline (unknown version) refused",
	} {
		body := []byte(`{"version":"` + version + `","schema":1}`)
		if got := refusedBaseline(body); got != want {
			t.Errorf("version %q: status %q; want %q", version, got, want)
		}
	}
}

// The start-up fetch runs only in normal window mode: never with -once,
// -headless or -no-open, which must not touch the network or the cache.
func TestHostedBaselineFetchOnlyInWindowMode(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var guards []string
	var stack []ast.Node
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "refreshHostedBaselineAtStart" {
				guard := "(none)"
				for i := len(stack) - 1; i >= 0; i-- {
					if s, ok := stack[i].(*ast.IfStmt); ok {
						var b strings.Builder
						_ = printer.Fprint(&b, fset, s.Cond)
						guard = b.String()
						if s.Else != nil {
							guard += " (with else)"
						}
						break
					}
				}
				guards = append(guards, guard)
			}
		}
		stack = append(stack, n)
		return true
	})
	if len(guards) != 1 || guards[0] != "!*once && !*headless && !*noOpen" {
		t.Fatalf("start-up fetch guards %q; want one call under !*once && !*headless && !*noOpen", guards)
	}
}
