package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// Only night/raw delivery is stubbed; pack admission and transfer use the real client.
type formatTransport struct {
	*Client
	local packTransport
}

func (f *formatTransport) UploadNight(ctx context.Context, n NightFile) (NightResult, error) {
	return f.local.UploadNight(ctx, n)
}
func (f *formatTransport) UploadRaw(ctx context.Context, in RawInput) error {
	return f.local.UploadRaw(ctx, in)
}
func (f *formatTransport) AbandonRaw(ctx context.Context, hash string) error {
	return f.local.AbandonRaw(ctx, hash)
}

type formatSite struct {
	mu           sync.Mutex
	client       *Client
	packs        map[int]PackInput
	starts       []int
	current      int
	stored       map[int][]byte
	confirmed    []int
	status       int
	code, stage  string
	refuseLegacy bool
}

func newFormatSite(t *testing.T, status int, code, stage string) *formatSite {
	t.Helper()
	f := &formatSite{packs: map[int]PackInput{1: syntheticPack(t, 1), 2: syntheticPack(t, 2)}, stored: map[int][]byte{}, confirmed: []int{}, status: status, code: code, stage: stage}
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.URL.Path == "/api/companion/me" {
			reply(w, 200, Identity{Role: "officer", IsOfficer: true})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/storage/") {
			var part int
			_, _ = fmt.Sscanf(r.URL.Path, "/storage/%d", &part)
			if r.Method != "PUT" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("x-upsert") != "false" {
				t.Error("pack storage isolation changed")
			}
			data, _ := io.ReadAll(r.Body)
			if f.current == 0 || part < 0 || part >= len(f.packs[f.current].Parts) || !bytes.Equal(data, f.packs[f.current].Parts[part].Gzip) {
				t.Error("pack bytes differ from selected format")
			}
			f.stored[part] = data
			reply(w, 200, map[string]any{})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/pack/start") {
			data, _ := io.ReadAll(r.Body)
			var manifest packManifest
			if json.Unmarshal(data, &manifest) != nil {
				t.Error("invalid start manifest")
			}
			format := manifest.FormatVersion
			f.starts = append(f.starts, format)
			p, ok := f.packs[format]
			if !ok || !bytes.Equal(data, p.Manifest) || r.URL.Path != "/api/raid-nights/"+p.NightID+"/pack/start" {
				t.Error("start changed exact selected pack")
			}
			if (format == 2 || f.refuseLegacy) && f.stage == "start" && f.code != "" {
				reply(w, f.status, map[string]any{"error": f.code})
				return
			}
			f.current = format
			parts := []any{}
			for i, part := range p.Parts {
				parts = append(parts, map[string]any{"part": i, "path": strings.TrimSuffix(part.Path, ".gz") + "-00000000-0000-4000-8000-000000000001.gz", "sha256": nightContentHash(part.Gzip), "bytes": len(part.Gzip), "state": "missing", "signedUrl": fmt.Sprintf("%s/storage/%d", f.client.base, i)})
			}
			reply(w, 200, map[string]any{"revision": manifest.Revision, "status": "pending", "confirmed": []int{}, "uploads": parts})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/pack/finish") {
			if f.stage == "finish" && f.code != "" {
				reply(w, f.status, map[string]any{"error": f.code})
				return
			}
			var body struct {
				Revision string
				Part     int
			}
			var manifest packManifest
			_ = json.Unmarshal(f.packs[f.current].Manifest, &manifest)
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Revision != manifest.Revision || f.stored[body.Part] == nil {
				t.Error("finish without uploaded bytes")
			}
			if !contains(f.confirmed, body.Part) {
				f.confirmed = append(f.confirmed, body.Part)
			}
			state := "pending"
			if len(f.confirmed) == len(f.packs[f.current].Parts) {
				state = "complete"
			}
			reply(w, 200, map[string]any{"revision": body.Revision, "status": state, "confirmed": f.confirmed})
			return
		}
		t.Error("unexpected route")
		reply(w, 404, map[string]any{"error": "not_found"})
	})
	f.client = c
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *formatSite) transport() *formatTransport {
	return &formatTransport{Client: f.client, local: packTransport{testTransport: testTransport{linked: true}, officer: true}}
}

func formatInput(t *testing.T) RawInput {
	t.Helper()
	in := queuedPackInput(t)
	in.Nights[0].Packs = []PackInput{syntheticPack(t, 1), syntheticPack(t, 2)}
	return in
}

func readFormatState(t *testing.T, dir string) (uploadState, map[string]time.Time) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "upload-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state uploadState
	var memo struct {
		PackFormatOneUntil map[string]time.Time `json:"packFormatOneUntil"`
	}
	if json.Unmarshal(data, &state) != nil || json.Unmarshal(data, &memo) != nil {
		t.Fatal("invalid queue state")
	}
	return state, memo.PackFormatOneUntil
}

// Each subsequent score has a new revision; accepted manifests remain immutable.
func (f *formatSite) nextInput(t *testing.T, revision string) RawInput {
	t.Helper()
	in := formatInput(t)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stored, f.confirmed, f.current = map[int][]byte{}, []int{}, 0
	for i := range in.Nights[0].Packs {
		p := &in.Nights[0].Packs[i]
		p.Manifest = bytes.ReplaceAll(p.Manifest, []byte(strings.Repeat("b", 64)), []byte(revision))
		for j := range p.Parts {
			p.Parts[j].Path = strings.ReplaceAll(p.Parts[j].Path, strings.Repeat("b", 64), revision)
		}
		var manifest packManifest
		_ = json.Unmarshal(p.Manifest, &manifest)
		f.packs[manifest.FormatVersion] = *p
	}
	in.Nights[0].Bytes = bytes.ReplaceAll(in.Nights[0].Bytes, []byte(strings.Repeat("b", 64)), []byte(revision))
	return in
}

func TestPackQueueFormatMemoClockRestartAndSite(t *testing.T) {
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprint(restart), func(t *testing.T) {
			f := newFormatSite(t, 409, "pack_format_unavailable", "start")
			dir := t.TempDir()
			start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
			now := start
			var m *Manager
			open := func() {
				var err error
				m, err = NewManager(dir, f.transport())
				if err != nil {
					t.Fatal(err)
				}
				m.now = func() time.Time { return now }
			}
			open()
			defer func() { m.Close() }()
			run := func(revision string, want []int) {
				if err := m.Enqueue(f.nextInput(t, revision)); err != nil {
					t.Fatal(err)
				}
				m.Start()
				waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
				f.mu.Lock()
				defer f.mu.Unlock()
				if !reflect.DeepEqual(f.starts, want) {
					t.Fatalf("starts=%v; want %v", f.starts, want)
				}
			}
			run(strings.Repeat("b", 64), []int{2, 1})
			_, memo := readFormatState(t, dir)
			if !memo[f.client.base].Equal(start.Add(24 * time.Hour)) {
				t.Fatal("memo not saved")
			}
			if restart {
				m.Close()
				c, err := NewClient(f.client.base, f.client.dir)
				if err != nil {
					t.Fatal(err)
				}
				c.backoff = time.Millisecond
				f.client = c
				open()
			}
			m.mu.Lock()
			now = start.Add(24*time.Hour - time.Nanosecond)
			m.mu.Unlock()
			run(strings.Repeat("c", 64), []int{2, 1, 1})
			_, memo = readFormatState(t, dir)
			if !memo[f.client.base].Equal(start.Add(24 * time.Hour)) {
				t.Fatal("cache hit extended memo")
			}
			m.mu.Lock()
			now = start.Add(24 * time.Hour)
			m.mu.Unlock()
			f.mu.Lock()
			f.code = ""
			f.mu.Unlock()
			run(strings.Repeat("d", 64), []int{2, 1, 1, 2})
			m.Close()

			// A different configured site must not inherit the first site's memo,
			// even when both managers use the same persisted queue directory.
			other := newFormatSite(t, 0, "", "")
			var err error
			m, err = NewManager(dir, other.transport())
			if err != nil {
				t.Fatal(err)
			}
			now = start.Add(time.Hour)
			m.now = func() time.Time { return now }
			if err = m.Enqueue(formatInput(t)); err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			m.Close()
			other.mu.Lock()
			defer other.mu.Unlock()
			if !reflect.DeepEqual(other.starts, []int{2}) {
				t.Fatal("memo leaked to another site", other.starts)
			}
			_, memo = readFormatState(t, dir)
			if len(memo) != 1 || !memo[f.client.base].Equal(start.Add(24*time.Hour)) {
				t.Fatal("accepted format 2 changed memo", memo)
			}
		})
	}
}

func TestPackFormatOneUnavailableIsTerminal(t *testing.T) {
	for _, status := range []int{400, 409, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			f := newFormatSite(t, status, "pack_format_unavailable", "start")
			f.refuseLegacy = true
			m, err := NewManager(t.TempDir(), f.transport())
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if err = m.Enqueue(queuedPackInput(t)); err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.PackMessage != "" })
			if m.Status().Pending != 0 {
				t.Fatal("format-1 refusal scheduled another retry", m.Status())
			}
			m.Close()
			f.mu.Lock()
			defer f.mu.Unlock()
			if !reflect.DeepEqual(f.starts, []int{1}) {
				t.Fatal("format-1 start retried", f.starts)
			}
		})
	}
}

func TestPackLegacySchemaFallbackIsStart400Only(t *testing.T) {
	for _, tc := range []struct {
		stage  string
		status int
	}{{"start", 409}, {"finish", 400}} {
		t.Run(fmt.Sprintf("%s-%d", tc.stage, tc.status), func(t *testing.T) {
			f := newFormatSite(t, tc.status, "invalid_pack", tc.stage)
			dir := t.TempDir()
			m, err := NewManager(dir, f.transport())
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if err = m.Enqueue(formatInput(t)); err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			m.Close()
			_, memo := readFormatState(t, dir)
			f.mu.Lock()
			defer f.mu.Unlock()
			if !reflect.DeepEqual(f.starts, []int{2}) || len(memo) != 0 {
				t.Fatal("non-admission refusal downgraded format", f.starts, memo)
			}
		})
	}
}

func TestPackQueueLegacySchemaFallback(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		onlyLegacy, refuseLegacy, memo bool
		want                           []int
	}{
		{"legacy-accepted", false, false, true, []int{2, 1}},
		{"both-refused", false, true, false, []int{2, 1}},
		{"legacy-only-refused", true, true, false, []int{1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFormatSite(t, 400, "invalid_pack", "start")
			f.refuseLegacy = tc.refuseLegacy
			dir := t.TempDir()
			m, err := NewManager(dir, f.transport())
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
			m.now = func() time.Time { return now }
			in := formatInput(t)
			if tc.onlyLegacy {
				in.Nights[0].Packs = []PackInput{syntheticPack(t, 1)}
			}
			if err = m.Enqueue(in); err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			m.Close()
			f.mu.Lock()
			defer f.mu.Unlock()
			if !reflect.DeepEqual(f.starts, tc.want) {
				t.Fatalf("starts=%v want=%v", f.starts, tc.want)
			}
			_, memo := readFormatState(t, dir)
			if tc.memo {
				if !memo[f.client.base].Equal(now.Add(24*time.Hour)) || f.current != 1 || len(f.confirmed) != len(f.packs[1].Parts) {
					t.Fatal("legacy acceptance did not memoize", memo)
				}
			} else if len(memo) != 0 {
				t.Fatal("refused legacy pack poisoned format memo", memo)
			}
		})
	}
}

func TestPackQueueFormatSelection(t *testing.T) {
	for _, tc := range []struct {
		name              string
		status            int
		code, stage       string
		starts            []int
		fallback, pending bool
	}{
		{"conflict-format", 409, "pack_format_unavailable", "start", []int{2, 1}, true, false},
		{"unavailable-format", 503, "pack_format_unavailable", "start", []int{2, 1}, true, false},
		{"other-status-format", 400, "pack_format_unavailable", "start", []int{2, 1}, true, false},
		{"ordinary-unavailable", 503, "unavailable", "start", []int{2, 2, 2}, false, true},
		{"finish-is-not-admission", 503, "pack_format_unavailable", "finish", []int{2}, false, true},
		{"accepted-extras", 0, "", "", []int{2}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFormatSite(t, tc.status, tc.code, tc.stage)
			transport := f.transport()
			dir := t.TempDir()
			m, err := NewManager(dir, transport)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
			m.now = func() time.Time { return now }
			var logs bytes.Buffer
			old := log.Writer()
			log.SetOutput(&logs)
			defer log.SetOutput(old)
			if err = m.Enqueue(formatInput(t)); err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.PackMessage != "" })
			m.Close()
			f.mu.Lock()
			defer f.mu.Unlock()
			if !reflect.DeepEqual(f.starts, tc.starts) {
				t.Fatalf("pack starts=%v; want %v", f.starts, tc.starts)
			}
			state, memo := readFormatState(t, dir)
			if tc.fallback {
				if len(memo) != 1 || !memo[f.client.base].Equal(now.Add(24*time.Hour)) {
					t.Fatal("missing per-site 24-hour memo", memo)
				}
				if !strings.Contains(logs.String(), "format 1") || strings.Contains(logs.String(), f.client.base) || strings.Contains(logs.String(), testToken) {
					t.Fatal("missing or unsafe fallback log")
				}
			} else if len(memo) != 0 {
				t.Fatal("non-format refusal/acceptance wrote memo", memo)
			}
			if tc.pending {
				if len(state.Jobs) != 1 || !state.Jobs[0].RawDone || state.Jobs[0].PackFailures != 1 || !state.Jobs[0].RetryAfter.After(now) {
					t.Fatal("existing durable retry lost")
				}
			} else {
				if len(state.Jobs) != 0 || m.Status().PackMessage != "Browse pack uploaded and confirmed." {
					t.Fatal("pack did not complete silently in same run", m.Status())
				}
				want := 2
				if tc.fallback {
					want = 1
				}
				if f.current != want || len(f.confirmed) != len(f.packs[want].Parts) || len(f.stored) != len(f.packs[want].Parts) {
					t.Fatal("selected pack parts not all uploaded")
				}
			}
			if transport.local.seen() != "night,raw" {
				t.Fatal("fallback repeated or retired original uploads")
			}
		})
	}
}
