package upload

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The site's night confirm answers 409 server_scored (the score-publish
// contract) when its server-scoring switch is on and the night is already
// scored by the server. The body is the contract fixture, byte for byte.
func serverScoredBody(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "score-publish", "app-confirm-409-server-scored.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const serverScoredText = "This night is scored by the site; this PC's night file is not needed."

// serverScoredSite is a night-file site whose confirm always answers
// 409 server_scored; the raw upload routes go to the raw contract fake.
func serverScoredSite(t *testing.T, officer bool) (*Client, *rawContractFake, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	body := serverScoredBody(t)
	f := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1}
	var issued, confirmed atomic.Int32
	var origin string
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/companion/me":
			if officer {
				reply(w, 200, map[string]any{"role": "officer", "isOfficer": true})
			} else {
				reply(w, 200, map[string]any{"role": "member", "isOfficer": false})
			}
		case "/api/raid-nights/upload-url":
			issued.Add(1)
			reply(w, 200, map[string]any{"path": "night-files/invented-scored.json.gz", "ticket": "invented-ticket", "signedUrl": origin + "/night-storage", "maxBytes": NightMaxBytes, "maxDecompressedBytes": NightMaxRawBytes})
		case "/night-storage":
			_, _ = io.Copy(io.Discard, r.Body)
			reply(w, 200, map[string]any{})
		case "/api/raid-nights/confirm":
			confirmed.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(409)
			_, _ = w.Write(body)
		default:
			f.serve(w, r)
		}
	})
	origin = server.URL
	f.url = origin
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	return c, f, &issued, &confirmed
}

func TestServerScoredConfirmIsKnownAndRemembered(t *testing.T) {
	c, _, issued, confirmed := serverScoredSite(t, false)
	file := rawInput(t, []byte("Invented server scored log\n")).Nights[0]
	for i := 0; i < 3; i++ {
		if i == 1 {
			reopened, err := NewClient(c.base, c.dir)
			if err != nil {
				t.Fatal(err)
			}
			c = reopened
		}
		_, err := c.UploadNight(context.Background(), file)
		var refusal *Refusal
		if !AsRefusal(err, &refusal) || refusal.Status != 409 || refusal.Code != "server_scored" {
			t.Fatalf("attempt %d: want 409 server_scored, got %#v (%v)", i, refusal, err)
		}
		if err.Error() != serverScoredText {
			t.Fatalf("attempt %d: status text %q", i, err.Error())
		}
		if retryable(err) {
			t.Fatal("server_scored must not be retried")
		}
	}
	if issued.Load() != 1 || confirmed.Load() != 1 {
		t.Fatalf("same night content asked again: issued=%d confirmed=%d", issued.Load(), confirmed.Load())
	}
	// Different night bytes are a new question for the site.
	file.Bytes = append(append([]byte(nil), file.Bytes...), '\n')
	if _, err := c.UploadNight(context.Background(), file); err == nil || confirmed.Load() != 2 {
		t.Fatalf("changed content must be asked once: err=%v confirmed=%d", err, confirmed.Load())
	}
	// Settings "Retry uploads" clears the memory like other night refusals.
	if err := c.ClearNightRefusals(); err != nil {
		t.Fatal(err)
	}
	file.Bytes = file.Bytes[:len(file.Bytes)-1]
	if _, err := c.UploadNight(context.Background(), file); err == nil || confirmed.Load() != 3 {
		t.Fatalf("cleared memory must ask again: err=%v confirmed=%d", err, confirmed.Load())
	}
}

func TestServerScoredNightSettlesJobWithClearStatus(t *testing.T) {
	c, f, _, confirmed := serverScoredSite(t, true)
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	in := rawInput(t, []byte("Invented server scored queue log\n"))
	if err := m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	s := waitStatus(t, m, func(s Status) bool {
		f.mu.Lock()
		complete := f.complete
		f.mu.Unlock()
		return !s.Busy && complete && s.Pending == 0
	})
	want := "Raw combat log uploaded and confirmed. The local file is kept. Night file: " + serverScoredText
	if s.Message != want {
		t.Fatalf("status %q; want %q", s.Message, want)
	}
	if strings.Contains(s.Message, "unexpected") {
		t.Fatal("server_scored shown as an unexpected response")
	}
	if s.PackMessage != "" {
		t.Fatalf("pack notice for a server-scored night: %q", s.PackMessage)
	}
	m.Wake()
	time.Sleep(150 * time.Millisecond)
	if confirmed.Load() != 1 || m.Status().Pending != 0 {
		t.Fatalf("server_scored retried: confirms=%d pending=%d", confirmed.Load(), m.Status().Pending)
	}
	// Scoring the same night again re-queues the same bytes: remembered, so
	// the site is not asked again.
	in2 := rawInput(t, []byte("Invented server scored queue log\n"))
	if err := m.Enqueue(in2); err != nil {
		t.Fatal(err)
	}
	m.Wake()
	time.Sleep(150 * time.Millisecond)
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if confirmed.Load() != 1 {
		t.Fatalf("remembered server_scored night asked again: confirms=%d", confirmed.Load())
	}
}

// scoredPackTransport is an officer whose night confirm is refused.
type scoredPackTransport struct {
	packTransport
	refusal *Refusal
}

func (f *scoredPackTransport) UploadNight(ctx context.Context, n NightFile) (NightResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "night")
	return NightResult{}, f.refusal
}

// The site keeps the server's browse pack for a server-scored night, so the
// app's pack is not wanted: no pack upload and no "not uploaded" warning.
// Any other night refusal keeps the existing officer notice.
func TestServerScoredOfficerPackNotice(t *testing.T) {
	for _, tc := range []struct {
		refusal *Refusal
		notice  bool
	}{
		{&Refusal{Status: 409, Code: "server_scored"}, false},
		{&Refusal{Status: 400, Code: "invalid_schema"}, true},
	} {
		t.Run(tc.refusal.Code, func(t *testing.T) {
			f := &scoredPackTransport{packTransport: packTransport{testTransport: testTransport{linked: true}, officer: true}, refusal: tc.refusal}
			m, err := NewManager(t.TempDir(), f)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if err = m.Enqueue(queuedPackInput(t)); err != nil {
				t.Fatal(err)
			}
			m.Start()
			s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			if f.seen() != "night,raw" {
				t.Fatal("calls", f.seen())
			}
			if got := strings.Contains(s.PackMessage, "Browse pack not uploaded"); got != tc.notice {
				t.Fatalf("pack notice %q (want notice=%t)", s.PackMessage, tc.notice)
			}
		})
	}
}

// mixedNightTransport is an officer whose night confirms are refused per
// night file name.
type mixedNightTransport struct {
	packTransport
	refusals map[string]*Refusal
}

func (f *mixedNightTransport) UploadNight(ctx context.Context, n NightFile) (NightResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "night")
	if r := f.refusals[n.Name]; r != nil {
		return NightResult{}, r
	}
	return NightResult{OK: true, Action: "insert", ID: "row"}, nil
}

// The pack notice is decided per night: a server-scored night in the same job
// stays quiet, but it must not hide the notice for another night whose pack
// really was not uploaded (its own refusal is cited), in either night order.
func TestServerScoredMixedNightsPackNotice(t *testing.T) {
	const packed, scored = "night-20260101-aaaaaaaa.json", "night-20260102-cccccccc.json"
	for _, scoredFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "packed_then_scored", true: "scored_then_packed"}[scoredFirst], func(t *testing.T) {
			in := queuedPackInput(t)
			in.Nights[0].Name = packed
			other := nightKind(t, in.Nights[0], scored, "raid", strings.Repeat("c", 64))
			if scoredFirst {
				in.Nights = []NightFile{other, in.Nights[0]}
			} else {
				in.Nights = append(in.Nights, other)
			}
			invalid := &Refusal{Status: 400, Code: "invalid_schema"}
			f := &mixedNightTransport{packTransport: packTransport{testTransport: testTransport{linked: true}, officer: true}, refusals: map[string]*Refusal{
				packed: invalid,
				scored: {Status: 409, Code: "server_scored"},
			}}
			m, err := NewManager(t.TempDir(), f)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if err = m.Enqueue(in); err != nil {
				t.Fatal(err)
			}
			m.Start()
			s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			if got := f.seen(); got != "night,night,raw" {
				t.Fatal("calls", got)
			}
			want := "Browse pack not uploaded: night file: " + invalid.Error() + " Night and raw uploads are kept."
			if s.PackMessage != want {
				t.Fatalf("pack notice %q; want %q", s.PackMessage, want)
			}
		})
	}
}
