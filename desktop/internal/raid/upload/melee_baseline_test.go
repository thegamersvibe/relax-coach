package upload

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
)

// W3 melee cells (D1 = b): their own route. The snapshot route an older app
// uses is never asked for melee cells, and the melee route is a separate GET.

var meleeBody = []byte(`{"schema":1,"version":"2026-12-20.1","synthetic":"melee"}`)

func twoRouteSite(t *testing.T) (*Client, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var paths []string
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/api/companion/baseline":
			serveBaseline(w, baselineBody, baselineTag(baselineBody))
		case "/api/companion/baseline-melee":
			serveBaseline(w, meleeBody, baselineTag(meleeBody))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	return c, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(paths)
	}
}

// The older-app path: FetchBaseline, unchanged, asks for the snapshot only
// and gets the snapshot's bytes, even from a site that serves melee cells.
func TestBaselineFetchNeverAsksForMeleeCells(t *testing.T) {
	c, paths := twoRouteSite(t)
	got, err := c.FetchBaseline(context.Background(), "")
	if err != nil || !bytes.Equal(got.Body, baselineBody) {
		t.Fatalf("baseline: %+v, %v", got, err)
	}
	if p := paths(); !slices.Equal(p, []string{"/api/companion/baseline"}) {
		t.Fatalf("requests %v", p)
	}
}

func TestMeleeBaselineUsesItsOwnRoute(t *testing.T) {
	c, paths := twoRouteSite(t)
	got, err := c.FetchMeleeBaseline(context.Background(), "")
	if err != nil || !bytes.Equal(got.Body, meleeBody) || got.ETag != baselineTag(meleeBody) {
		t.Fatalf("melee: %+v, %v", got, err)
	}
	if p := paths(); !slices.Equal(p, []string{"/api/companion/baseline-melee"}) {
		t.Fatalf("requests %v", p)
	}
}

func TestMeleeBaselineNotLinkedMakesNoRequest(t *testing.T) {
	hits := 0
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) { hits++ })
	if _, err := c.FetchMeleeBaseline(context.Background(), ""); !errors.Is(err, ErrBaselineNotLinked) {
		t.Fatalf("unlinked: %v", err)
	}
	if hits != 0 {
		t.Fatalf("unlinked app sent %d requests", hits)
	}
}
