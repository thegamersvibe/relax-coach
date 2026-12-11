package raidworker

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// The review's probe: a 409 finish naming server_scored and then another
// known code under a duplicate key must not be read as either code. A lenient
// decode took the last one (sources_changed, ErrChanged) and dropped the
// journal entry. It is a protocol error: the entry is kept, nothing is merged
// and nothing held. waiting offers no night, so the entry's finish is the
// run's only job and Merged counts that entry alone. finish is sent exactly
// once: a worker that never asks (the same ErrProtocol without a request)
// must not pass.
func TestServerScoredDuplicateOtherCodeKeepsJournal(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	f.ready = false
	hash := strings.Repeat("a", 64)
	site, srv := newScoredSite(t, f, http.StatusConflict, []byte(`{"error":"server_scored","error":"sources_changed"}`), hash)
	c := mergeConfig(t, f)
	c.SiteURL = srv.URL
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	st.pending[hash] = publication{NightID: f.night}
	if err = st.save(); err != nil {
		t.Fatal(err)
	}
	s, err := Run(context.Background(), c, io.Discard)
	if err != ErrRetry || len(s.Retired) != 0 || s.Merged != 0 || len(s.Pending) != 1 {
		t.Fatalf("%+v %v", s, err)
	}
	if finishes, starts, _ := site.counts(hash); finishes != 1 || starts != 0 {
		t.Fatalf("finishes=%d starts=%d, want one finish and no start", finishes, starts)
	}
	st, err = openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, kept := st.pending[hash]; !kept {
		t.Fatalf("duplicate-code reply dropped the entry: %+v", st.pending)
	}
	if len(st.failures) != 0 {
		t.Fatalf("duplicate-code reply held a night: %+v", st.failures)
	}
}
