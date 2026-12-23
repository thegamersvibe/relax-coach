package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Composed app fixture follows upload's httptest wire contract. Night success
// models admitted device routes, not proof that a deployed site admits devices.
// The upload package retains its relink and full resume/refusal tests.
type raidUploadServer struct {
	mu        sync.Mutex
	t         *testing.T
	server    *httptest.Server
	calls     []string
	nights    [][]byte
	manifests map[string]upload.Manifest
	raw       map[string][]byte
	complete  map[string]bool
	abandoned map[string]bool
	confirmed map[string]bool
	holdPath  string
	entered   chan struct{}
	release   chan struct{}
	holdOnce  sync.Once
	extension func(http.ResponseWriter, *http.Request, []byte) bool
}

func newRaidUploadServer(t *testing.T) *raidUploadServer {
	t.Helper()
	f := &raidUploadServer{t: t, manifests: map[string]upload.Manifest{}, raw: map[string][]byte{}, complete: map[string]bool{}, abandoned: map[string]bool{}, confirmed: map[string]bool{}, entered: make(chan struct{}), release: make(chan struct{})}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}
func raidUploadHash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (f *raidUploadServer) serve(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	f.mu.Unlock()
	if strings.HasPrefix(r.URL.Path, f.holdPath) && f.holdPath != "" {
		hold := false
		f.holdOnce.Do(func() { hold = true })
		if hold {
			close(f.entered)
			select {
			case <-f.release:
			case <-r.Context().Done():
				return
			}
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.extension != nil && f.extension(w, r, body) {
		return
	}
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(v); err != nil {
			f.t.Error(err)
		}
	}
	if strings.HasPrefix(r.URL.Path, "/storage/") {
		if r.Method != "PUT" || r.Header.Get("Content-Type") != "application/gzip" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("x-upsert") != "false" {
			f.t.Error("Storage credential/MIME boundary")
		}
		z, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			f.t.Error(err)
			w.WriteHeader(400)
			return
		}
		raw, err := io.ReadAll(z)
		_ = z.Close()
		if err != nil {
			f.t.Error(err)
		}
		if r.URL.Path == "/storage/night" {
			f.nights = append(f.nights, raw)
		} else {
			hash := strings.TrimPrefix(r.URL.Path, "/storage/raw/")
			m, ok := f.manifests[hash]
			if !ok || len(m.Parts) != 1 || m.RawHash != raidUploadHash(raw) || m.RawBytes != int64(len(raw)) || m.Parts[0].SHA256 != raidUploadHash(body) || m.Parts[0].Bytes != int64(len(body)) || m.Parts[0].RawSHA256 != raidUploadHash(raw) || m.Parts[0].RawBytes != int64(len(raw)) {
				f.t.Error("raw manifest does not bind actual compressed/original bytes")
			}
			f.raw[hash] = raw
		}
		reply(map[string]any{})
		return
	}
	if r.Header.Get("Authorization") != "Bearer synthetic-device" {
		f.t.Error("missing device credential")
	}
	switch r.URL.Path {
	case "/api/companion/me":
		if r.Method != "GET" {
			f.t.Error("identity method")
		}
		reply(map[string]any{"role": "member", "isOfficer": false})
	case "/api/raid-nights/upload-url":
		if len(body) != 0 || r.Header.Get("Origin") != f.server.URL {
			f.t.Error("night issuance boundary")
		}
		reply(map[string]any{"path": "night-files/12345678-1234-4234-9234-123456789abc.json.gz", "ticket": "synthetic-device-ticket", "signedUrl": f.server.URL + "/storage/night", "maxBytes": upload.NightMaxBytes, "maxDecompressedBytes": upload.NightMaxRawBytes})
	case "/api/raid-nights/confirm":
		var v map[string]string
		if json.Unmarshal(body, &v) != nil || len(v) != 2 || v["path"] != "night-files/12345678-1234-4234-9234-123456789abc.json.gz" || v["ticket"] != "synthetic-device-ticket" {
			f.t.Error("night confirm body")
		}
		if r.Header.Get("Cookie") != "" {
			f.t.Error("device night confirm used a cookie")
		}
		reply(map[string]any{"ok": true, "action": "insert", "id": "synthetic-night-row", "duplicateOf": nil})
	case "/api/raid-logs/upload/start":
		var m upload.Manifest
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.DisallowUnknownFields()
		if dec.Decode(&m) != nil || m.PartCount != 1 || len(m.Parts) != 1 || len(m.NightIDs) == 0 || m.Logger == "" || m.PartsDigest != raidUploadHash([]byte(m.Parts[0].RawSHA256)) {
			f.t.Error("invalid composed manifest")
			w.WriteHeader(400)
			return
		}
		f.manifests[m.RawHash] = m
		p := m.Parts[0]
		key := "raw/" + m.RawHash + "/part-000-00000000-0000-4000-8000-000000000001.gz"
		reply(map[string]any{"rawHash": m.RawHash, "status": "pending", "confirmed": []int{}, "maxPartBytes": upload.PartMaxBytes, "maxRawBytes": upload.RawMaxBytes, "uploads": []any{map[string]any{"part": 0, "path": key, "sha256": p.SHA256, "bytes": p.Bytes, "state": "missing", "signedUrl": f.server.URL + "/storage/raw/" + m.RawHash}}})
	case "/api/raid-logs/upload/confirm", "/api/raid-logs/upload/finish", "/api/raid-logs/upload/abandon":
		var v map[string]json.RawMessage
		var hash string
		if json.Unmarshal(body, &v) != nil || json.Unmarshal(v["rawHash"], &hash) != nil {
			f.t.Error("raw control body")
		}
		status := "pending"
		if strings.HasSuffix(r.URL.Path, "/confirm") {
			var part int
			if len(v) != 2 || json.Unmarshal(v["part"], &part) != nil || part != 0 || f.raw[hash] == nil {
				f.t.Error("confirm before PUT or wrong body")
			}
			f.confirmed[hash] = true
		} else {
			if len(v) != 1 {
				f.t.Error("finish/abandon body")
			}
			if strings.HasSuffix(r.URL.Path, "/finish") {
				if !f.confirmed[hash] {
					f.t.Error("finish before confirm")
				}
				f.complete[hash], status = true, "complete"
			} else {
				f.abandoned[hash], status = true, "abandoned"
			}
		}
		reply(map[string]any{"rawHash": hash, "status": status, "confirmed": []int{0}})
	default:
		// The pack exchange has its own test (raid_pack_upload_test.go).
		if strings.HasPrefix(r.URL.Path, "/api/raid-nights/") && strings.HasSuffix(r.URL.Path, "/pack/start") && len(f.nights) > 0 {
			w.WriteHeader(409)
			reply(map[string]any{"error": "revision_mismatch"})
			return
		}
		f.t.Error("unexpected route", r.URL.Path)
		w.WriteHeader(404)
	}
}

func raidAutoUploads(t *testing.T, b *nativeBridge, linked, enabled bool) (*upload.Manager, *raidUploadServer, string) {
	t.Helper()
	f := newRaidUploadServer(t)
	dir := t.TempDir()
	if linked {
		if err := os.WriteFile(filepath.Join(dir, "device-token"), []byte("synthetic-device"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m, _, err := newGuildUploads(f.server.URL, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !enabled {
		if err := m.SetEnabled(false); err != nil {
			t.Fatal(err)
		}
	}
	b.services.uploads = m
	t.Cleanup(func() {
		raidAutoNoCopies(t, filepath.Dir(configPath()), dir)
	})
	t.Cleanup(m.Close) // join worker before the HTTP fixture shuts down
	t.Cleanup(func() {
		select {
		case <-f.release:
		default:
			close(f.release)
		}
	})
	return m, f, dir
}
func raidAutoLog(t *testing.T, game string) (string, []byte) {
	t.Helper()
	path := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
	raw := raidBossBoundaryLog(t, true, true, false, 1)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raidAutoNoCopies(t, game) })
	raidAutoQuiet(t, path)
	return path, raw
}
func raidAutoQuiet(t *testing.T, path string) {
	t.Helper()
	quiet := time.Now().Add(-upload.QuietPeriod - time.Minute)
	if err := os.Chtimes(path, quiet, quiet); err != nil {
		t.Fatal(err)
	}
}
func raidAutoWait(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			t.Fatal("upload worker did not reach the expected state")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestRaidAutoUploadCompletes(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	m, f, stateDir := raidAutoUploads(t, b, true, true)
	html := raidCallHTML(t, b, "raidOpen", path)
	if !strings.Contains(html, "Night file saved:") || !strings.Contains(html, `id="raid-ranked"`) {
		t.Fatal("score did not retain its local page/result")
	}
	if s := m.Status(); s.Pending != 1 {
		t.Fatalf("successful score did not auto-enqueue: %+v", s)
	}
	if note, err := b.Call("guildUploadNotice", nil); err != nil || note != upload.NoticeText {
		t.Fatal("automatic score consumed or changed the once-only notice", note, err)
	}
	if note, err := b.Call("guildUploadNotice", nil); err != nil || note != "" {
		t.Fatal("notice repeated", note, err)
	}
	dir := filepath.Join(filepath.Dir(configPath()), "raids")
	files, err := filepath.Glob(filepath.Join(dir, "night-*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected the original written night file, got %v: %v", files, err)
	}
	night, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	original := files[0]
	if _, err := os.Stat(strings.TrimSuffix(original, ".json") + ".html"); err != nil {
		t.Fatal("officer page missing", err)
	}
	var state struct {
		Jobs []struct{ Input upload.RawInput }
	}
	queued, err := os.ReadFile(filepath.Join(stateDir, "upload-state.json"))
	if err != nil || json.Unmarshal(queued, &state) != nil || len(state.Jobs) != 1 {
		t.Fatal("missing persisted queue", err)
	}
	in := state.Jobs[0].Input
	if in.Path != path || len(in.Nights) != 1 || in.Nights[0].Name != filepath.Base(original) || !bytes.Equal(in.Nights[0].Bytes, night) {
		t.Fatal("queue did not use the original night file and raw path")
	}
	raidAutoNoCopies(t, filepath.Dir(configPath()))
	m.Start()
	raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy })
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.complete[raidUploadHash(raw)] || !bytes.Equal(f.raw[raidUploadHash(raw)], raw) || len(f.nights) != 1 || !bytes.Equal(f.nights[0], night) {
		t.Fatal("score-to-night/raw completion lost original bytes")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, raw) {
		t.Fatal("source log changed", err)
	}
}

// No automatic scoring/upload action may create a duplicate raid JSON anywhere
// under the app profile, raw source folder, or persistent upload state.
func raidAutoNoCopies(t *testing.T, roots ...string) {
	t.Helper()
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if strings.HasPrefix(entry.Name(), "raid-") && strings.HasSuffix(entry.Name(), ".json") {
				t.Errorf("unexpected duplicate raid JSON: %s", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
