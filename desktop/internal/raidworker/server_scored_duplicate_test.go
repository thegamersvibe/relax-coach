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
// journal entry. It is a protocol error: the entry is kept and nothing held.
func TestServerScoredDuplicateOtherCodeKeepsJournal(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	hash := strings.Repeat("a", 64)
	_, srv := newScoredSite(t, f, http.StatusConflict, []byte(`{"error":"server_scored","error":"sources_changed"}`), hash)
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
	if err == nil || len(s.Retired) != 0 {
		t.Fatalf("%+v %v", s, err)
	}
	st, err = openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, kept := st.pending[hash]; !kept {
		t.Fatalf("duplicate-code reply dropped the entry: %+v", st.pending)
	}
	if hold, held := st.failures[f.night]; held && (hold.Reason == "server_scored" || hold.Reason == "sources_changed") {
		t.Fatalf("duplicate-code reply settled the night: %+v", hold)
	}
}
