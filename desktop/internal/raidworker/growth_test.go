package raidworker

import (
	"context"
	"io"
	"testing"
)

func TestFrozenLossDoesNothingNewVerifiedSourceRemergesOnce(t *testing.T) {
	full, thin := syntheticLog(t, true, false), syntheticLog(t, false, false)
	f := newFakeSite(t, full, thin)
	c := mergeConfig(t, f)
	if _, e := Run(context.Background(), c, io.Discard); e != nil {
		t.Fatal(e)
	}
	// Waiting is the site authority: retained coverage refuses a shrinking set.
	f.sources = f.sources[:1]
	if s, e := Run(context.Background(), c, io.Discard); e != nil || s.Merged != 0 || f.finishes != 1 {
		t.Fatalf("loss reprocessed: %+v %v", s, e)
	}
	// Mirror the site's growth-only decision with a new verified source.
	raw := append(append([]byte{}, thin...), []byte("\n")...)
	m, z := fixtureManifest(raw)
	m.NightIDs = []string{f.night}
	path := "/source/new"
	f.blobs[path] = z[0]
	f.sources = append(f.sources, Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: path, SignedURL: f.server.URL + path}}})
	f.ready = true
	if s, e := Run(context.Background(), c, io.Discard); e != nil || s.Merged != 1 || f.finishes != 2 {
		t.Fatalf("growth: %+v %v finishes=%d", s, e, f.finishes)
	}
	if s, e := Run(context.Background(), c, io.Discard); e != nil || s.Merged != 0 || f.finishes != 2 {
		t.Fatalf("repeated growth: %+v %v", s, e)
	}
}
func TestOnlyOneMatchingSourceDoesNotStart(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, true, true))
	s, e := Run(context.Background(), mergeConfig(t, f), io.Discard)
	if e != ErrMembership || s.Dropped != 1 || f.starts != 0 {
		t.Fatalf("%+v %v starts=%d", s, e, f.starts)
	}
}
