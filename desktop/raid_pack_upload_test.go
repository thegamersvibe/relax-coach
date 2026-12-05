package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

func TestRaidPackBuildFailureKeepsSavedNightAndRaw(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	m, f, _ := raidAutoUploads(t, b, true, true)
	f.extension = func(w http.ResponseWriter, r *http.Request, body []byte) bool {
		if r.URL.Path != "/api/companion/me" {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"role": "officer", "isOfficer": true})
		return true
	}
	// A regular file cannot contain temporary fight captures; no source parser or
	// scoring error is involved, and the uploader has its own state directory.
	t.Setenv("TMPDIR", path)
	t.Setenv("TMP", path)
	t.Setenv("TEMP", path)
	html := raidCallHTML(t, b, "raidOpen", path)
	if !strings.Contains(html, "Night file saved:") || strings.Contains(html, "Browse pack not built:") {
		t.Fatal("unknown role built a pack before night admission")
	}
	if m.Status().Pending != 1 {
		t.Fatal("pack build failure discarded uploads")
	}
	m.Start()
	raidAutoWait(t, func() bool { s := m.Status(); return !s.Busy && s.Pending == 0 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.complete[raidUploadHash(raw)] || len(f.nights) != 1 {
		t.Fatal("night/raw not uploaded")
	}
	if !strings.Contains(m.Status().PackMessage, "temporary fight storage") {
		t.Fatal(m.Status())
	}
}

func TestRaidPackAutoUploadEndToEnd(t *testing.T) {
	for _, refused := range []bool{false, true} {
		t.Run(fmt.Sprint(refused), func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			path, _ := raidAutoLog(t, game)
			raw := raidPackLog(t)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			raidAutoQuiet(t, path)
			m, f, _ := raidAutoUploads(t, b, true, true)
			pages, err := readRaidPagesSelected(bytes.NewReader(raw), nil, b.raidRules, "", -1, true)
			if err != nil {
				t.Fatal(err)
			}
			var want upload.PackInput
			for _, p := range pages[0].BrowsePacks {
				var h struct{ FormatVersion int }
				_ = json.Unmarshal(p.Manifest, &h)
				if h.FormatVersion == 2 {
					want = p
				}
			}
			if len(want.Parts) == 0 {
				t.Fatal("fixture produced no format-2 pack")
			}
			confirmed := []int{}
			uploaded := map[int][]byte{}
			started := false
			complete := false
			var manifest struct {
				Revision      string
				FormatVersion int
			}
			_ = json.Unmarshal(want.Manifest, &manifest)
			f.extension = func(w http.ResponseWriter, r *http.Request, body []byte) bool {
				reply := func(status int, v any) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(status)
					_ = json.NewEncoder(w).Encode(v)
				}
				if r.URL.Path == "/api/companion/me" {
					reply(200, map[string]any{"role": "officer", "isOfficer": true})
					return true
				}
				if strings.HasPrefix(r.URL.Path, "/pack-storage/") {
					if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("x-upsert") != "false" || r.Header.Get("Content-Type") != "application/gzip" {
						t.Error("pack leaked auth or allowed overwrite")
					}
					var i int
					_, _ = fmt.Sscanf(r.URL.Path, "/pack-storage/%d", &i)
					if !started || i < 0 || i >= len(want.Parts) {
						t.Error("part before start")
						reply(400, map[string]any{})
						return true
					}
					uploaded[i] = append([]byte(nil), body...)
					reply(200, map[string]any{})
					return true
				}
				if !strings.Contains(r.URL.Path, "/pack/") {
					return false
				}
				if r.Header.Get("Authorization") != "Bearer synthetic-device" {
					t.Error("pack lacks device admission")
				}
				if r.URL.Path == "/api/raid-nights/"+want.NightID+"/pack/start" {
					accepted := false
					for _, call := range f.calls {
						if call == "POST /api/raid-nights/confirm" {
							accepted = true
						}
					}
					if !accepted || len(f.nights) == 0 || !bytes.Equal(f.nights[0], pages[0].NightFile.Bytes) {
						t.Error("pack before exact night accepted")
					}
					if !bytes.Equal(body, want.Manifest) {
						t.Error("start did not send exact writer manifest")
					}
					if refused {
						reply(409, map[string]any{"error": "revision_mismatch"})
						return true
					}
					started = true
					descriptors := []any{}
					for i, p := range want.Parts {
						descriptors = append(descriptors, map[string]any{"part": i, "path": strings.TrimSuffix(p.Path, ".gz") + "-00000000-0000-4000-8000-000000000001.gz", "sha256": raidUploadHash(p.Gzip), "bytes": len(p.Gzip), "state": "missing", "signedUrl": fmt.Sprintf("%s/pack-storage/%d", f.server.URL, i)})
					}
					reply(200, map[string]any{"revision": manifest.Revision, "status": "pending", "confirmed": confirmed, "uploads": descriptors})
					return true
				}
				if r.URL.Path != "/api/raid-nights/"+want.NightID+"/pack/finish" {
					t.Error("wrong pack route")
				}
				var control map[string]json.RawMessage
				_ = json.Unmarshal(body, &control)
				var revision string
				var part int
				_ = json.Unmarshal(control["revision"], &revision)
				_ = json.Unmarshal(control["part"], &part)
				if len(control) != 2 || revision != manifest.Revision || uploaded[part] == nil {
					t.Error("wrong part finish or revision")
				}
				confirmed = append(confirmed, part)
				status := "pending"
				if len(confirmed) == len(want.Parts) {
					complete = true
					status = "complete"
				}
				reply(200, map[string]any{"revision": revision, "status": status, "confirmed": confirmed})
				return true
			}
			html := raidCallHTML(t, b, "raidOpen", path)
			if !strings.Contains(html, "Night file saved:") {
				t.Fatal("night missing")
			}
			m.Start()
			raidAutoWait(t, func() bool { s := m.Status(); return !s.Busy && s.Pending == 0 })
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.complete[raidUploadHash(raw)] {
				t.Fatal("pack prevented raw completion")
			}
			if refused {
				if complete || len(uploaded) != 0 || !strings.Contains(m.Status().PackMessage, "revision mismatch") {
					t.Fatal("revision mismatch was not fail-soft", m.Status())
				}
				return
			}
			if !complete || len(uploaded) != len(want.Parts) {
				t.Fatal("pack not completed")
			}
			for i, p := range want.Parts {
				if !bytes.Equal(uploaded[i], p.Gzip) {
					t.Fatal("uploaded pack differs from writer output")
				}
			}
		})
	}
}
