package raidworker

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// partServer serves one source part's gzip bytes, cut after `cut` bytes. With
// hold, it flushes the cut bytes and holds the response open until the client
// goes away: a download still in progress, which the run's end or the part's
// own request timeout cuts off. Without hold, the cut bytes are the whole,
// properly ended response: a truncated part with nothing cancelled.
type partServer struct {
	srv  *httptest.Server
	sent chan struct{} // closed once the cut bytes are flushed
	once sync.Once
}

func newPartServer(t *testing.T, z []byte, cut int, hold bool) *partServer {
	t.Helper()
	p := &partServer{sent: make(chan struct{})}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hold {
			w.Header().Set("Content-Length", strconv.Itoa(cut))
		}
		w.WriteHeader(200)
		_, _ = w.Write(z[:cut])
		w.(http.Flusher).Flush()
		p.once.Do(func() { close(p.sent) })
		if hold {
			select {
			case <-r.Context().Done():
			case <-time.After(30 * time.Second):
			}
		}
	}))
	t.Cleanup(p.srv.Close)
	return p
}

// partCut is where a source part's download stops: inside the gzip header
// (gzip.NewReader) or inside the deflate body (the copy and gz.Close).
type partCut struct {
	name string
	at   func(z []byte) int
}

var partCuts = []partCut{
	{"header", func([]byte) int { return 2 }},
	{"body", func(z []byte) int { return len(z) / 2 }},
}

// readEnd is how the read of a source part ends, and what the night's
// journal must then hold: budget_exhausted at the run's deadline, no entry
// for a shutdown (the parent canceled, as SIGTERM does), transfer_incomplete
// for a part stalled past its own request timeout while the run goes on, and
// part_integrity_failed only for a truncated part with nothing cancelled.
type readEnd struct {
	name    string
	hold    bool
	timeout time.Duration // the per-request (per-part) timeout
	ctx     func(p *partServer) (context.Context, context.CancelFunc)
	journal error // nil: not journaled
}

var readEnds = []readEnd{
	{"cancel", true, 10 * time.Second, func(p *partServer) (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		go func() { shutdownMidRead(ctx, p, cancel) }()
		return ctx, cancel
	}, nil},
	{"deadline", true, 10 * time.Second, func(*partServer) (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.Background(), 300*time.Millisecond)
	}, ErrBudget},
	{"stall", true, 300 * time.Millisecond, func(*partServer) (context.Context, context.CancelFunc) {
		return context.WithCancel(context.Background())
	}, ErrTransfer},
	{"truncated", false, 10 * time.Second, func(*partServer) (context.Context, context.CancelFunc) {
		return context.WithCancel(context.Background())
	}, ErrIntegrity},
}

// shutdownMidRead cancels the run once the client has had time to receive
// the response headers and the flushed bytes, so the cancel lands inside the
// body read rather than in the request itself (as in buiden's probe, 300 ms).
func shutdownMidRead(ctx context.Context, p *partServer, cancel context.CancelFunc) {
	select {
	case <-p.sent:
	case <-ctx.Done():
		return
	}
	select {
	case <-time.After(300 * time.Millisecond):
		cancel()
	case <-ctx.Done():
	}
}

func partSource(t *testing.T, url string) (Source, []byte) {
	t.Helper()
	m, z := fixtureManifest(syntheticLog(t, true, false))
	if len(z[0]) < 40 {
		t.Fatalf("fixture part too small to cut inside its body: %d bytes", len(z[0]))
	}
	return Source{Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "/part", SignedURL: url + "/part"}}}, z[0]
}

func checkJournal(t *testing.T, label string, ctx context.Context, err error, want error) {
	t.Helper()
	journaled, record := journalCause(ctx, err)
	t.Logf("%s=%v ctxErr=%v journal=%v record=%t", label, err, ctx.Err(), journaled, record)
	if want == nil {
		if record {
			t.Fatalf("a shutdown cut the read and was journaled as %v (read error %v)", journaled, err)
		}
		return
	}
	if !record || journaled != want {
		t.Fatalf("journal=%v record=%t, want %v (read error %v)", journaled, record, want, err)
	}
}

// buiden's probe on PR #137, as a regression test: a source part's download
// cut off by the run's deadline or by a shutdown is not a corrupt part, at
// either cut point.
func TestObservePartReadCutIsNotIntegrity(t *testing.T) {
	for _, cut := range partCuts {
		for _, end := range readEnds {
			t.Run(cut.name+"/"+end.name, func(t *testing.T) {
				_, z := partSource(t, "http://127.0.0.1:1")
				p := newPartServer(t, z, cut.at(z), end.hold)
				s, _ := partSource(t, p.srv.URL)
				c := newClient(configFor(t, p.srv.URL), testToken)
				c.timeout = end.timeout
				ctx, cancel := end.ctx(p)
				defer cancel()
				_, err := c.observe(ctx, s, io.Discard)
				if err == nil {
					t.Fatal("a cut part was observed whole")
				}
				checkJournal(t, "observeErr", ctx, err, end.journal)
			})
		}
	}
}

// The same cut through a whole merge: the night's journal entry.
func TestMergeSourceDownloadCutJournal(t *testing.T) {
	for _, end := range readEnds {
		t.Run(end.name, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			c := pipelineMergeConfig(t, f)
			c.RequestTimeout = end.timeout
			c.Budget = time.Minute
			_, z := partSource(t, "http://127.0.0.1:1")
			p := newPartServer(t, z, 2, end.hold)
			for i := range f.sources {
				f.sources[i].Parts[0].SignedURL = p.srv.URL + f.sources[i].Parts[0].Path
			}
			seeded := seedFailure(t, c, f.night, ErrTransfer, 3)
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch end.name {
			case "cancel":
				go func() { shutdownMidRead(parent, p, cancel) }()
			case "deadline":
				c.Budget = time.Second
			}
			s, err := Run(parent, c, io.Discard)
			starts, puts, _ := f.published()
			if err == nil || starts != 0 || puts != 0 || s.Merged != 0 {
				t.Fatalf("want a failed run with nothing uploaded; got %v starts=%d puts=%d merged=%d", err, starts, puts, s.Merged)
			}
			got := storedFailure(t, c, f.night)
			t.Logf("runErr=%v journal=%+v", err, s.Failures)
			if end.journal == nil {
				if len(s.Failures) != 0 || got.Reason != seeded.Reason || got.Attempts != seeded.Attempts || !got.NextRetry.Equal(seeded.NextRetry) {
					t.Fatalf("a shutdown mid-download was journaled: got %+v (summary %+v), want %+v", got, s.Failures, seeded)
				}
				if err == ErrIntegrity {
					t.Fatalf("a shutdown mid-download ended the run as %v", err)
				}
				return
			}
			if len(s.Failures) != 1 || s.Failures[0].Reason != end.journal.Error() || got.Reason != end.journal.Error() || got.Attempts != seeded.Attempts+1 {
				t.Fatalf("journal: got %+v (summary %+v), want %s at attempt %d", got, s.Failures, end.journal, seeded.Attempts+1)
			}
		})
	}
}

// finish's own whole-file verify downloads the merged parts. A cut there
// keeps its transfer class (journalCause then sees the run's end), and only a
// verify failure nothing cancelled is reported as finish's retry_required.
func TestFinishVerifyCutKeepsTransferClass(t *testing.T) {
	want := map[string]error{"cancel": nil, "deadline": ErrBudget, "stall": ErrTransfer, "truncated": ErrRetry}
	for _, end := range readEnds {
		t.Run(end.name, func(t *testing.T) {
			_, z := partSource(t, "http://127.0.0.1:1")
			p := newPartServer(t, z, len(z)/2, end.hold)
			s, _ := partSource(t, p.srv.URL)
			s.Receipt = "verify-receipt"
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				switch {
				case !strings.HasSuffix(r.URL.Path, "/upload"):
					w.WriteHeader(404)
				case body["action"] == "finish":
					w.WriteHeader(503)
					_, _ = io.WriteString(w, `{"error":"try_again"}`)
				case body["action"] == "verify_source":
					_ = json.NewEncoder(w).Encode(s)
				default:
					w.WriteHeader(400)
				}
			}))
			t.Cleanup(site.Close)
			c := newClient(configFor(t, site.URL), testToken)
			c.timeout = end.timeout
			ctx, cancel := end.ctx(p)
			defer cancel()
			err := c.finish(ctx, s.Manifest.RawHash)
			if err == nil {
				t.Fatal("finish succeeded over a cut verify")
			}
			checkJournal(t, "finishErr", ctx, err, want[end.name])
			if end.name == "truncated" && err != ErrRetry {
				t.Fatalf("a verify failure nothing cancelled: finish returned %v, want %v", err, ErrRetry)
			}
		})
	}
}

// eofHook cancels the run the moment the first part's body reports EOF, so a
// shutdown lands deterministically between two parts: the next part's check
// of the run's context fails with budget_exhausted.
type eofHook struct {
	rt     http.RoundTripper
	path   string
	cancel context.CancelFunc
}

func (h eofHook) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := h.rt.RoundTrip(r)
	if err == nil && r.URL.Path == h.path {
		resp.Body = eofBody{resp.Body, h.cancel}
	}
	return resp, err
}

type eofBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b eofBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.cancel()
	}
	return n, err
}

// A shutdown between two parts of finish's whole-file verify (the first part
// read whole) is not journaled either.
func TestFinishVerifyShutdownBetweenPartsIsNotJournaled(t *testing.T) {
	m, z := fixtureManifest(syntheticLog(t, true, false), syntheticLog(t, false, false))
	parts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/part0":
			_, _ = w.Write(z[0])
		case "/part1":
			t.Error("the second part was requested after the shutdown")
			_, _ = w.Write(z[1])
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(parts.Close)
	s := Source{Manifest: m, Receipt: "verify-receipt"}
	for i, o := range m.Parts {
		path := "/part" + strconv.Itoa(i)
		s.Parts = append(s.Parts, Download{Object: o.Object, Path: path, SignedURL: parts.URL + path})
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["action"] {
		case "finish":
			w.WriteHeader(503)
			_, _ = io.WriteString(w, `{"error":"try_again"}`)
		case "verify_source":
			_ = json.NewEncoder(w).Encode(s)
		default:
			w.WriteHeader(400)
		}
	}))
	t.Cleanup(site.Close)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := newClient(configFor(t, site.URL), testToken)
	c.http.Transport = eofHook{http.DefaultTransport, "/part0", cancel}
	err := c.finish(ctx, m.RawHash)
	if err == nil || ctx.Err() == nil {
		t.Fatalf("want a finish cut by the shutdown; got err=%v ctx=%v", err, ctx.Err())
	}
	checkJournal(t, "finishErr", ctx, err, nil)
}
