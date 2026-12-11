package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// PR #144 review r7, note 1. A start reply acknowledges the start only when it
// is a real acceptance: status complete, or status pending with upload
// descriptors uploadParts would act on (raw and pack parts matching the
// manifests, a valid night upload). Any other 200 for the right raw hash is a
// protocol error that must leave "startUnacked": true on disk, so the next
// run's hash-only finish complete (this token's earlier row) is not counted as
// this publication.

// badStartSite answers every start with reply(siteReply) instead of the fake
// site's own reply, and every finish with complete for the hash (the old row).
type badStartSite struct {
	f   *fakeSite
	srv *httptest.Server

	mu                     sync.Mutex
	starts, finishRequests int
}

func newBadStartSite(t *testing.T, reply func(hash string, site []byte) []byte) (*badStartSite, Config) {
	t.Helper()
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	f.scoreConfig = fixtureConfig(t)
	x := &badStartSite{f: f}
	x.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		var control struct {
			Action  string `json:"action"`
			RawHash string `json:"rawHash"`
		}
		_ = json.Unmarshal(b, &control)
		if r.URL.Path != workerBase+"upload" || (control.Action != "start" && control.Action != "finish") {
			f.serve(w, r)
			return
		}
		x.mu.Lock()
		defer x.mu.Unlock()
		if control.Action == "finish" {
			x.finishRequests++
			_, _ = io.WriteString(w, `{"rawHash":"`+control.RawHash+`","status":"complete"}`)
			return
		}
		x.starts++
		site := httptest.NewRecorder()
		f.serve(site, r)
		if site.Code != http.StatusOK {
			t.Errorf("fixture: the fake site refused start: %d %s", site.Code, site.Body.String())
		}
		_, _ = w.Write(reply(f.expected, site.Body.Bytes()))
	}))
	t.Cleanup(x.srv.Close)
	c := pipelineMergeConfig(t, f)
	c.SiteURL = x.srv.URL
	return x, c
}

func (x *badStartSite) counts() (starts, finishRequests, puts int) {
	x.mu.Lock()
	starts, finishRequests = x.starts, x.finishRequests
	x.mu.Unlock()
	_, puts, _ = x.f.published()
	return
}

// rewriteStart edits the fake site's real pending reply.
func rewriteStart(t *testing.T, edit func(map[string]json.RawMessage)) func(string, []byte) []byte {
	return func(_ string, site []byte) []byte {
		var reply map[string]json.RawMessage
		if err := json.Unmarshal(site, &reply); err != nil {
			t.Errorf("fixture: start reply: %v", err)
		}
		edit(reply)
		b, _ := json.Marshal(reply)
		return b
	}
}

func TestStartReplyOutsideContractKeepsStartUnacked(t *testing.T) {
	cases := map[string]func(*testing.T) func(string, []byte) []byte{
		// The reviewer's probe: HTTP 200, the right rawHash, nothing else.
		"no status, no uploads": func(*testing.T) func(string, []byte) []byte {
			return func(hash string, _ []byte) []byte { return []byte(`{"rawHash":"` + hash + `"}`) }
		},
		"pending, empty uploads": func(*testing.T) func(string, []byte) []byte {
			return func(hash string, _ []byte) []byte {
				return []byte(`{"rawHash":"` + hash + `","status":"pending","uploads":[],"packUploads":[]}`)
			}
		},
		"pending, no pack uploads": func(t *testing.T) func(string, []byte) []byte {
			return rewriteStart(t, func(r map[string]json.RawMessage) { delete(r, "packUploads") })
		},
		"pending, bad night upload state": func(t *testing.T) func(string, []byte) []byte {
			return rewriteStart(t, func(r map[string]json.RawMessage) {
				r["nightUpload"] = json.RawMessage(`{"path":"night","state":"lost","maxBytes":1}`)
			})
		},
		"unknown status, real uploads": func(t *testing.T) func(string, []byte) []byte {
			return rewriteStart(t, func(r map[string]json.RawMessage) { r["status"] = json.RawMessage(`"queued"`) })
		},
	}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			x, c := newBadStartSite(t, reply(t))
			hash, night := x.f.expected, x.f.night
			s, err := Run(context.Background(), c, io.Discard)
			if starts, finishes, puts := x.counts(); err != ErrProtocol || s.Merged != 0 || starts != 1 || finishes != 0 || puts != 0 {
				t.Fatalf("run 1: a start reply outside the contract is site_protocol_invalid, nothing uploaded: %+v err=%v starts=%d finish=%d puts=%d", s, err, starts, finishes, puts)
			}
			requireUnacked(t, "run 1", c, hash)

			expireBackoff(t, c, night)
			s, err = Run(context.Background(), c, io.Discard)
			starts, finishes, puts := x.counts()
			if s.Merged != 0 {
				t.Fatalf("run 2: the old row's finish complete was counted as this publication: %+v err=%v", s, err)
			}
			if err != ErrProtocol || finishes != 1 || starts != 2 || puts != 0 {
				t.Fatalf("run 2: reconciliation must rebuild the night and re-start it: %+v err=%v starts=%d finish=%d puts=%d", s, err, starts, finishes, puts)
			}
			requireUnacked(t, "run 2", c, hash)
		})
	}
}
