package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// PR #151 round 3, after merging main (#145). A 2xx restart reply retires the
// row's keys and admits the next start as a first start, so it is read as
// strictly as finish's complete and the start reply: unique keys, no reply
// key in another case and no error key beside the status. encoding/json would
// drop the error and take the last of "status"/"Status", so such a reply
// would pass as restarted.

// restartReplySite serves the fake site, replacing the body of its restart
// reply with reply(hash) when reply is set. The fake site still handles the
// restart (it is the real site's reply plus a contradiction).
type restartReplySite struct {
	f   *fakeSite
	srv *httptest.Server

	mu    sync.Mutex
	reply func(hash string) string
}

func newRestartReplySite(t *testing.T, f *fakeSite, c *Config) *restartReplySite {
	t.Helper()
	x := &restartReplySite{f: f}
	x.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		var control struct {
			Action  string `json:"action"`
			RawHash string `json:"rawHash"`
		}
		_ = json.Unmarshal(b, &control)
		x.mu.Lock()
		reply := x.reply
		x.mu.Unlock()
		if r.URL.Path != workerBase+"upload" || control.Action != "restart" || reply == nil {
			f.serve(w, r)
			return
		}
		site := httptest.NewRecorder()
		f.serve(site, r)
		if site.Code != http.StatusOK {
			t.Errorf("fixture: the fake site refused restart: %d %s", site.Code, site.Body.String())
		}
		_, _ = io.WriteString(w, reply(control.RawHash))
	}))
	t.Cleanup(x.srv.Close)
	c.SiteURL = x.srv.URL
	return x
}

func (x *restartReplySite) set(reply func(hash string) string) {
	x.mu.Lock()
	x.reply = reply
	x.mu.Unlock()
}

func (f *fakeSite) counts() (restarts, startCalls int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.restarts, f.startCalls
}

// restartPending is run 1 of TestRestartThenStartUnderEachSiteSemantics: a
// start from another build reaches the site and its reply is lost, so the
// next resume restarts the site's pending row. It returns the entry's hash.
func restartPending(t *testing.T, f *fakeSite, c Config) string {
	t.Helper()
	f.score = &fakeScore{calls: map[string]int{}, restartSupported: true}
	f.failAt = "start"
	if _, e := Run(context.Background(), c, io.Discard); e == nil {
		t.Fatal("run 1 did not stop at start")
	}
	entries := readJournal(t, c)
	var hash string
	for h, p := range entries {
		hash, p.Engine = h, "raid-worker-old"
		entries[h] = p
	}
	b, _ := json.Marshal(entries)
	if len(entries) != 1 || os.WriteFile(filepath.Join(c.StateDir, "pending.json"), b, 0600) != nil {
		t.Fatalf("journal %v", entries)
	}
	f.reservedPack = []byte(`{"formatVersion":2,"revision":"old"}`)
	return hash
}

func TestRestartReplyStrictDecode(t *testing.T) {
	refused := map[string]func(h string) string{
		"error beside restarted": func(h string) string {
			return `{"rawHash":"` + h + `","status":"restarted","error":"x"}`
		},
		"null error beside restarted": func(h string) string {
			return `{"rawHash":"` + h + `","status":"restarted","error":null}`
		},
		"Status twin after restarted": func(h string) string {
			return `{"rawHash":"` + h + `","status":"restarted","Status":"x"}`
		},
		"Status twin before restarted": func(h string) string {
			return `{"rawHash":"` + h + `","Status":"x","status":"restarted"}`
		},
		"duplicate status": func(h string) string {
			return `{"rawHash":"` + h + `","status":"x","status":"restarted"}`
		},
		"RawHash twin": func(h string) string {
			return `{"rawHash":"` + h + `","status":"restarted","RawHash":"` + h + `"}`
		},
	}
	for name, reply := range refused {
		t.Run("refused/"+name, func(t *testing.T) {
			f, c := identitySite(t, fixtureConfig(t))
			x := newRestartReplySite(t, f, &c)
			hash := restartPending(t, f, c)
			x.set(reply)
			_, before := f.counts()
			s, e := Run(context.Background(), c, io.Discard)
			restarts, starts := f.counts()
			if e != ErrProtocol || restarts != 1 || s.Restarted != 0 || s.Merged != 0 || starts != before {
				t.Fatalf("a contradictory restart reply is site_protocol_invalid and sends no start: %v restarts=%d starts %d -> %d %+v", e, restarts, before, starts, s)
			}
			if p, ok := readJournal(t, c)[hash]; !ok || p.Engine != "raid-worker-old" {
				t.Fatalf("the entry and its identity must be kept: %s", pendingOnDisk(t, c))
			}
		})
	}
	// The same wrapper passing the site's own reply restarts and publishes.
	f, c := identitySite(t, fixtureConfig(t))
	newRestartReplySite(t, f, &c)
	restartPending(t, f, c)
	s, e := Run(context.Background(), c, io.Discard)
	if restarts, _ := f.counts(); e != nil || restarts != 1 || s.Restarted != 1 || s.Merged != 1 || len(readJournal(t, c)) != 0 {
		t.Fatalf("a clean restarted reply: %v restarts=%d %+v", e, restarts, s)
	}
}

// #145's keepIdentity save (an entry another build or config journaled takes
// this build's identity once the site admits its start) sits behind the full
// start acceptance: a contradictory start reply leaves the entry's old engine
// and config on disk and the start unacknowledged.
func TestContradictoryStartKeepsPendingIdentity(t *testing.T) {
	contradiction := fixedReply(func(h string) string {
		return `{"rawHash":"` + h + `","status":"pending","Status":"complete"}`
	})
	x, c := newBadStartSite(t, contradiction)
	hash, night := x.f.expected, x.f.night
	if _, err := Run(context.Background(), c, io.Discard); err != ErrProtocol {
		t.Fatalf("run 1: %v", err)
	}
	entries := readJournal(t, c)
	p, ok := entries[hash]
	if !ok || p.Engine != Version || p.Config == "" {
		t.Fatalf("run 1 journal: %s", pendingOnDisk(t, c))
	}
	p.Engine, p.Config = "raid-worker-old", "rules=old;baseline=old"
	entries[hash] = p
	b, _ := json.Marshal(entries)
	if e := os.WriteFile(filepath.Join(c.StateDir, "pending.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
	expireBackoff(t, c, night)
	// Run 2: finish answers complete for the unacknowledged start (no
	// evidence of a row to restart), so the night is rebuilt and started
	// again with the entry's identity kept until the start is accepted.
	s, err := Run(context.Background(), c, io.Discard)
	if starts, finishes, puts := x.counts(); err != ErrProtocol || s.Merged != 0 || s.Restarted != 0 || starts != 2 || finishes != 1 || puts != 0 {
		t.Fatalf("run 2: %+v err=%v starts=%d finish=%d puts=%d", s, err, starts, finishes, puts)
	}
	requireUnacked(t, "run 2", c, hash)
	if got := readJournal(t, c)[hash]; got.Engine != "raid-worker-old" || got.Config != "rules=old;baseline=old" {
		t.Fatalf("a refused start reply overwrote the pending identity: %s", pendingOnDisk(t, c))
	}
}
