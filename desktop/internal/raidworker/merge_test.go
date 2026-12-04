package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
)

type fakeSite struct {
	reviseBaseline         bool
	sourceCalls            int
	coverage               []string
	mu                     sync.Mutex
	server                 *httptest.Server
	sources                []Source
	blobs                  map[string][]byte
	night, expected        string
	ready                  bool
	starts, finishes, puts int
	started                bool
	confirmed              map[string]bool
	uploaded               map[string]bool
	reports                []SourceResult
	failAt                 string
	failed                 bool
	requireVerify          bool
	verifying              bool
	whole                  bool
	revision               string
	manifest               Manifest
}

func newFakeSite(t *testing.T, raws ...[]byte) *fakeSite {
	t.Helper()
	f := &fakeSite{blobs: map[string][]byte{}, ready: true, confirmed: map[string]bool{}, uploaded: map[string]bool{}}
	analyses, e := Analyze(context.Background(), bytes.NewReader(raws[0]), rules(t))
	if e != nil || len(analyses) != 1 {
		t.Fatal(e)
	}
	f.night = analyses[0].NightID
	f.expected = sum(raws[0])
	f.revision = analyses[0].Revision
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	for i, r := range raws {
		m, z := fixtureManifest(r)
		m.NightIDs = []string{f.night}
		path := fmt.Sprintf("/source/%d", i)
		f.blobs[path] = z[0]
		f.sources = append(f.sources, Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: path, SignedURL: f.server.URL + path}}})
	}
	return f
}
func (f *fakeSite) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if b, ok := f.blobs[r.URL.Path]; ok {
		if r.Header.Get("Authorization") != "" {
			w.WriteHeader(403)
			return
		}
		w.Write(b)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/put/") {
		if r.Method != "PUT" || r.Header.Get("Authorization") != "" || r.Header.Get("Content-Type") != "application/gzip" {
			w.WriteHeader(403)
			return
		}
		if f.uploaded[r.URL.Path] {
			w.WriteHeader(409)
			return
		}
		b, _ := io.ReadAll(r.Body)
		f.blobs[r.URL.Path+"/read"] = b
		f.uploaded[r.URL.Path] = true
		f.puts++
		f.respond(w, "put", map[string]any{"ok": true})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+testToken {
		w.WriteHeader(401)
		return
	}
	if strings.HasSuffix(r.URL.Path, "ping") {
		json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		return
	}
	if strings.HasSuffix(r.URL.Path, "waiting") {
		n := []string{}
		if f.ready {
			n = append(n, f.night)
		}
		f.respond(w, "waiting", map[string]any{"nights": n, "next": nil})
		return
	}
	var body map[string]json.RawMessage
	_ = json.NewDecoder(r.Body).Decode(&body)
	if strings.HasSuffix(r.URL.Path, "originals") {
		receipt := "test-receipt"
		if f.reviseBaseline {
			f.sourceCalls++
			receipt = "original-snapshot"
			if f.sourceCalls > 1 {
				receipt = "new-snapshot"
			}
		}
		f.respond(w, "sources", map[string]any{"originals": f.sources, "receipt": receipt})
		return
	}
	var action string
	_ = json.Unmarshal(body["action"], &action)
	switch action {
	case "verify_jobs":
		jobs := []Job{}
		if f.verifying {
			jobs = append(jobs, Job{RawHash: f.expected, Source: "merged"})
		}
		f.respond(w, "verify_jobs", map[string]any{"jobs": jobs, "next": nil})
	case "verify_source":
		f.respond(w, "verify_source", Source{Manifest: f.manifest, Parts: []Download{{Object: f.manifest.Parts[0].Object, Path: "/put/raw", SignedURL: f.server.URL + "/put/raw/read"}}, Receipt: "verify-receipt"})
	case "verify_result":
		f.verifying = false
		f.whole = true
		f.respond(w, "verify_result", map[string]any{"status": "pending", "wholeFile": "verified"})
	case "start":
		if f.reviseBaseline {
			var receipt string
			json.Unmarshal(body["receipt"], &receipt)
			if receipt == "original-snapshot" {
				w.WriteHeader(409)
				io.WriteString(w, `{"error":"sources_changed"}`)
				return
			}
		}
		_ = json.Unmarshal(body["manifest"], &f.manifest)
		_ = json.Unmarshal(body["sourceResults"], &f.reports)
		if f.manifest.RawHash != f.expected {
			w.WriteHeader(400)
			return
		}
		for _, report := range f.reports {
			if report.Status == "raw_hash_mismatch" {
				w.WriteHeader(409)
				io.WriteString(w, `{"error":"raw_hash_mismatch"}`)
				f.ready = false
				return
			}
		}
		for _, source := range f.sources {
			if source.Role == "baseline" {
				found := false
				for _, r := range f.reports {
					if r.RawHash == source.Manifest.RawHash && r.Status == "verified" {
						found = true
					}
				}
				if !found {
					w.WriteHeader(409)
					io.WriteString(w, `{"error":"sources_unverified"}`)
					return
				}
			}
		}
		if !f.started {
			f.starts++
			f.started = true
		}
		var pack PackManifest
		_ = json.Unmarshal(body["pack"], &pack)
		descriptor := func(target string, o Object) Upload {
			state := "missing"
			url := f.server.URL + "/put/" + target
			if f.uploaded["/put/"+target] {
				state = "uploaded"
				url = ""
			}
			if f.confirmed[target] {
				state = "confirmed"
				url = ""
			}
			return Upload{Object: o, Part: 0, Path: "/put/" + target, State: state, SignedURL: url}
		}
		draft := &DraftUpload{Path: "/put/draft", State: "missing", SignedURL: f.server.URL + "/put/draft", MaxBytes: 8 << 20}
		if f.uploaded["/put/draft"] {
			draft.State = "uploaded"
			draft.SignedURL = ""
		}
		f.respond(w, "start", Started{RawHash: f.expected, Status: "pending", Uploads: []Upload{descriptor("raw", f.manifest.Parts[0].Object)}, PackUploads: []Upload{descriptor("pack", pack.Browse)}, NightUpload: draft})
	case "confirm":
		var target string
		_ = json.Unmarshal(body["target"], &target)
		f.confirmed[target] = true
		f.respond(w, "confirm_"+target, map[string]any{"status": "pending"})
	case "finish":
		if !f.confirmed["raw"] || !f.confirmed["pack"] || !f.uploaded["/put/draft"] {
			w.WriteHeader(409)
			io.WriteString(w, `{"error":"parts_pending"}`)
			return
		}
		if f.requireVerify && !f.whole {
			f.verifying = true
			w.WriteHeader(503)
			io.WriteString(w, `{"error":"try_again","progress":{"wholeFile":"pending"}}`)
			return
		}
		roots := map[string]bool{}
		for _, r := range f.reports {
			if r.Status != "verified" {
				continue
			}
			for _, source := range f.sources {
				if source.Manifest.RawHash == r.RawHash {
					for _, h := range source.Coverage {
						roots[h] = true
					}
				}
			}
		}
		f.coverage = nil
		for h := range roots {
			f.coverage = append(f.coverage, h)
		}
		sort.Strings(f.coverage)
		if f.ready {
			f.finishes++
			f.ready = false
		}
		f.respond(w, "finish", map[string]any{"rawHash": f.expected, "status": "complete"})
	default:
		w.WriteHeader(400)
	}
}
func (f *fakeSite) respond(w http.ResponseWriter, step string, v any) {
	if !f.failed && f.failAt == step {
		f.failed = true
		w.WriteHeader(503)
		io.WriteString(w, `{"error":"try_again"}`)
		return
	}
	json.NewEncoder(w).Encode(v)
}

// Only this test supplies an explicit synthetic transport pack. No fake browse
// writer is built into the shipped worker; the baseline lacks W10.
func packFixture(t *testing.T, c *Config, revision string) {
	t.Helper()
	c.PackDir = t.TempDir()
	dir := filepath.Join(c.PackDir, revision)
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	b := zip([]byte(`{"syntheticTransportProbe":true}`))
	p := PackManifest{FormatVersion: 1, Revision: revision, Browse: Object{SHA256: sum(b), Bytes: int64(len(b))}, Fights: []FightObject{}, TotalBytes: int64(len(b))}
	j, _ := json.Marshal(p)
	for name, data := range map[string][]byte{"manifest.json": j, "browse.json.gz": b} {
		if e := os.WriteFile(filepath.Join(dir, name), data, 0600); e != nil {
			t.Fatal(e)
		}
	}
}
func mergeConfig(t *testing.T, f *fakeSite) Config {
	c := configFor(t, f.server.URL)
	c.RulesDir = "../../../rules/raid"
	packFixture(t, &c, f.revision)
	return c
}
func TestTwoSourceReferenceMergeAndDrop(t *testing.T) {
	full, thin := syntheticLog(t, true, false), syntheticLog(t, false, false)
	wrong := syntheticLog(t, true, true)
	f := newFakeSite(t, full, thin, wrong)
	var out bytes.Buffer
	s, e := Run(context.Background(), mergeConfig(t, f), &out)
	if e != nil || s.Merged != 1 || s.Dropped != 1 {
		t.Fatalf("%+v %v", s, e)
	}
	status := map[string]string{}
	for _, r := range f.reports {
		status[r.RawHash] = r.Status
	}
	if f.starts != 1 || f.finishes != 1 || len(f.reports) != 3 || status[sum(wrong)] != "dropped" || status[sum(full)] != "verified" || status[sum(thin)] != "verified" {
		t.Fatalf("starts=%d finishes=%d reports=%v", f.starts, f.finishes, f.reports)
	}
}
func TestCrashRetryEveryBoundaryIsIdempotent(t *testing.T) {
	for _, step := range []string{"waiting", "sources", "start", "put", "confirm_raw", "confirm_pack", "finish", "verify_source", "verify_result"} {
		t.Run(step, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			f.failAt = step
			f.requireVerify = strings.HasPrefix(step, "verify_")
			c := mergeConfig(t, f)
			var out bytes.Buffer
			_, _ = Run(context.Background(), c, &out)
			for i := 0; i < 5 && f.ready; i++ {
				_, _ = Run(context.Background(), c, &out)
			}
			if f.ready || f.starts != 1 || f.finishes != 1 || f.puts != 3 {
				t.Fatalf("ready=%t starts=%d finishes=%d puts=%d", f.ready, f.starts, f.finishes, f.puts)
			}
			if strings.Contains(out.String(), testToken) {
				t.Fatal("token in output")
			}
		})
	}
}
func TestMissingPackFailsClosedAndFrozenDoesNothing(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	c := mergeConfig(t, f)
	c.PackDir = ""
	_, e := Run(context.Background(), c, io.Discard)
	if e != ErrPackUnavailable || f.starts != 0 {
		t.Fatalf("%v starts=%d", e, f.starts)
	}
	f.ready = false
	if _, e = Run(context.Background(), c, io.Discard); e != nil || f.starts != 0 {
		t.Fatalf("%v starts=%d", e, f.starts)
	}
}
