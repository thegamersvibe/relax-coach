package upload

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPackSameLengthDigestMismatchMakesNoSiteRequest(t *testing.T) {
	testPackLocalRefusalBeforeSite(t, func(p *PackInput) {
		// A gzip-header timestamp byte changes the digest, not size or payload.
		p.Parts[0].Gzip[4] ^= 1
	})
}

func TestPackFormatOneExtrasMakesNoSiteRequest(t *testing.T) {
	testPackLocalRefusalBeforeSite(t, func(p *PackInput) {
		var manifest map[string]any
		if err := json.Unmarshal(p.Manifest, &manifest); err != nil {
			t.Fatal(err)
		}
		manifest["extras"] = []any{}
		p.Manifest, _ = json.Marshal(manifest)
	})
}

func testPackLocalRefusalBeforeSite(t *testing.T, change func(*PackInput)) {
	t.Helper()
	p := syntheticPack(t, 1)
	var calls atomic.Int32
	// This deliberately permissive site would accept the invalid manifest.
	// The client must refuse locally instead of relying on site validation.
	parts := []any{}
	confirmed := []int{}
	for i, part := range p.Parts {
		parts = append(parts, map[string]any{"part": i, "path": strings.TrimSuffix(part.Path, ".gz") + "-00000000-0000-4000-8000-000000000001.gz", "sha256": nightContentHash(part.Gzip), "bytes": len(part.Gzip), "state": "confirmed"})
		confirmed = append(confirmed, i)
	}
	response := map[string]any{"revision": strings.Repeat("b", 64), "status": "complete", "confirmed": confirmed, "uploads": parts}
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		reply(w, 200, response)
	})
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	if err := c.UploadPack(context.Background(), p); err != nil || calls.Load() != 1 {
		t.Fatal("valid control did not reach and complete at the site", err, calls.Load())
	}
	calls.Store(0)
	before := len(p.Parts[0].Gzip)
	change(&p)
	if len(p.Parts[0].Gzip) != before {
		t.Fatal("fixture changed the part length")
	}
	err := c.UploadPack(context.Background(), p)
	if !errors.Is(err, errPackInvalid) || calls.Load() != 0 {
		t.Fatal("invalid pack escaped local admission", err, "site requests", calls.Load())
	}
}

type rawOnceTransientPackClient struct {
	*formatTransport
	rawCalls atomic.Int32
}

func (f *rawOnceTransientPackClient) UploadRaw(context.Context, RawInput) error {
	if f.rawCalls.Add(1) == 1 {
		return &Refusal{Status: 503, Code: "unavailable"}
	}
	return nil
}

func TestPackDoneCheckpointMakesNoFurtherSiteRequests(t *testing.T) {
	site := newFormatSite(t, 0, "", "")
	f := &rawOnceTransientPackClient{formatTransport: site.transport()}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(queuedPackInput(t)); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && f.rawCalls.Load() == 1 })
	m.mu.Lock()
	jobs, done := len(m.state.Jobs), 0
	if jobs == 1 {
		done = len(m.state.Jobs[0].PacksDone)
	}
	m.mu.Unlock()
	site.mu.Lock()
	first := len(site.starts)
	site.mu.Unlock()
	if jobs != 1 || done != 1 || first != 1 {
		t.Fatal("test never checkpointed a completed pack beside pending raw", jobs, done, first)
	}
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	site.mu.Lock()
	later := len(site.starts) - first
	site.mu.Unlock()
	if f.rawCalls.Load() != 2 || later != 0 {
		t.Fatal("raw retry sent a completed pack to the HTTP site", f.rawCalls.Load(), later)
	}
	t.Logf("later pack HTTP start requests=%d", later)
}
