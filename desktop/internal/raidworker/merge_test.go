package raidworker

import (
	"bytes"
	"compress/gzip"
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
	"time"
)

// fakeSite mirrors the public version-1 worker surface at site #7, 3ab6f54.
// Database-only proof and terminal fields stay server-side.
type fakeSite struct {
	verifiedRawHash          string
	terminalStatus           map[string]string
	terminalAt               map[string]time.Time
	evaluations              map[string]map[string]string
	candidates, waitingAfter []string
	sourceLimitAt            string
	limitReplies             int
	reviseBaseline           bool
	sourceCalls              int
	coverage                 []string
	mu                       sync.Mutex
	server                   *httptest.Server
	sources                  []Source
	blobs                    map[string][]byte
	night, expected          string
	ready                    bool
	starts, finishes, puts   int
	started                  bool
	confirmed                map[string]bool
	uploaded                 map[string]bool
	reports                  []SourceResult
	failAt                   string
	failed                   bool
	requireVerify            bool
	verifying                bool
	whole                    bool
	revision                 string
	manifest                 Manifest
	pack                     PackManifest // the last start's pack descriptor
	packJSON                 []byte       // the same descriptor as the worker sent it
	packParts                int
	// stallOriginals, when it reports true, holds that originals call open
	// until the worker gives up on it (its run budget or request timeout).
	stallOriginals func() bool
	stalled        bool
	// scoreConfig, when set, answers score/config as the site's worker
	// action does (score_config_test.go); nil answers 404, a site without it.
	scoreConfig    *fakeScoreConfig
	configCalls    int      // score/config requests
	configBodies   int      // documents sent with their body (downloads)
	configRequests [][]byte // the request bodies, in order
	configReaders  []string // each request's X-Raid-Rules-Reader values, in order
	// paths records every request path, in order (score_mode_test.go).
	paths []string
	// score, when set, serves the score/* worker routes and the upload
	// restart action (score_mode_test.go); nil answers them 404 (today's
	// site without S-C, and no score queue).
	score *fakeScore
	// reservedPack, when set, is the pack JSON of an earlier start whose
	// merged row is still pending: a start with any other pack answers
	// upload_conflict until restart clears it (0028:458-459).
	reservedPack []byte
	restarts     int
	// abandoned: a restart under score.restartMode restartBlock set the
	// reserved pack row abandoned (deleted_at) instead of deleting it.
	abandoned          bool
	abandonedConflicts int // starts refused because of an abandoned row
	finishBusy         int // finish answers 503 try_again this many times
	startCalls         int // start actions received
}

func newFakeSite(t *testing.T, raws ...[]byte) *fakeSite {
	t.Helper()
	f := &fakeSite{terminalStatus: map[string]string{}, terminalAt: map[string]time.Time{}, evaluations: map[string]map[string]string{}, blobs: map[string][]byte{}, ready: true, confirmed: map[string]bool{}, uploaded: map[string]bool{}}
	analyses, e := Analyze(context.Background(), bytes.NewReader(syntheticNightSegment(t, raws[0])), rules(t))
	if e != nil || len(analyses) != 1 {
		t.Fatal(e)
	}
	f.night = analyses[0].NightID
	f.expected = sum(syntheticNightSegment(t, raws[0]))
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

// published reads the start, PUT and finish counts under the fake's lock.
// Handler goroutines write them, and a run that ends on a request the fake
// never answered (a hijacked reply, a stalled or cancelled call) leaves no
// reply that orders the test's read after those writes.
func (f *fakeSite) published() (starts, puts, finishes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starts, f.puts, f.finishes
}

func (f *fakeSite) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	f.paths = append(f.paths, r.URL.Path)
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
		after := r.URL.Query().Get("after")
		f.waitingAfter = append(f.waitingAfter, after)
		candidates := append([]string{}, f.candidates...)
		if len(candidates) == 0 {
			candidates = []string{f.night}
		}
		sort.Strings(candidates)
		page := []string{}
		for _, id := range candidates {
			if id > after {
				page = append(page, id)
				if len(page) == 101 {
					break
				}
			}
		}
		var next *string
		if len(page) > 100 {
			next = &page[99]
			page = page[:100]
		}
		n := []string{}
		for _, id := range page {
			if id == f.night && f.ready && len(f.sources) <= 201 {
				n = append(n, id)
			}
		}
		f.respond(w, "waiting", map[string]any{"nights": n, "next": next})
		return
	}
	if strings.HasSuffix(r.URL.Path, scoreConfigPath) {
		f.serveScoreConfig(w, r)
		return
	}
	if strings.Contains(r.URL.Path, "/score/") {
		if f.score == nil {
			w.WriteHeader(404)
			return
		}
		f.serveScore(w, r)
		return
	}
	var body map[string]json.RawMessage
	_ = json.NewDecoder(r.Body).Decode(&body)
	if strings.HasSuffix(r.URL.Path, "originals") {
		if f.sourceLimit(w, "sources") {
			return
		}
		if f.stallOriginals != nil && f.stallOriginals() {
			f.stalled = true
			// Read the body to EOF so the server notices the client hang up.
			_, _ = io.Copy(io.Discard, r.Body)
			f.mu.Unlock()
			select {
			case <-r.Context().Done():
			case <-time.After(30 * time.Second):
			}
			f.mu.Lock()
			w.WriteHeader(503)
			return
		}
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
	fields := map[string][]string{
		"verify_jobs":   {"action", "after"},
		"verify_source": {"action", "rawHash", "source"},
		"verify_result": {"action", "receipt", "observedRawHash", "observedRawBytes"},
		"start":         {"action", "receipt", "manifest", "pack", "sourceResults"},
		"confirm":       {"action", "rawHash", "target", "part"},
		"finish":        {"action", "rawHash"},
		"restart":       {"action", "rawHash"},
	}[action]
	allowed := map[string]bool{}
	for _, k := range fields {
		allowed[k] = true
	}
	for k := range body {
		if !allowed[k] {
			w.WriteHeader(400)
			return
		}
	}
	if action != "verify_jobs" && len(body) != len(fields) {
		w.WriteHeader(400)
		return
	}
	switch action {
	case "restart":
		// S-C.2 (score-publish/CONTRACT.md). Without it the site answers
		// 400 invalid_action, as today's raid_log_store does.
		if f.score == nil || !f.score.restartSupported {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"error":"invalid_action"}`)
			return
		}
		var hash string
		_ = json.Unmarshal(body["rawHash"], &hash)
		f.restarts++
		if f.score.restartMode == restartBlock {
			// Pre-amendment S-C.2: the pack row keeps its key (night_id,
			// revision) with deleted_at set.
			f.abandoned = true
		} else { // restartDelete, the amended contract
			f.reservedPack = nil
		}
		f.started = false
		f.confirmed = map[string]bool{}
		for k := range f.uploaded {
			delete(f.uploaded, k)
		}
		f.respond(w, "restart", map[string]any{"rawHash": hash, "status": "restarted"})
	case "verify_jobs":
		jobs := []Job{}
		if f.verifying {
			jobs = append(jobs, Job{RawHash: f.expected, Source: "merged"})
		}
		f.respond(w, "verify_jobs", map[string]any{"jobs": jobs, "next": nil})
	case "verify_source":
		if !f.verifying {
			w.WriteHeader(409)
			_, _ = io.WriteString(w, `{"error":"not_ready"}`)
			return
		}
		f.respond(w, "verify_source", Source{Manifest: f.manifest, Parts: []Download{{Object: f.manifest.Parts[0].Object, Path: "/put/raw", SignedURL: f.server.URL + "/put/raw/read"}}, Receipt: "verify-receipt"})
	case "verify_result":
		var hash, receipt string
		var count int64
		_ = json.Unmarshal(body["observedRawHash"], &hash)
		_ = json.Unmarshal(body["observedRawBytes"], &count)
		_ = json.Unmarshal(body["receipt"], &receipt)
		if !f.verifying || receipt != "verify-receipt" {
			w.WriteHeader(409)
			_, _ = io.WriteString(w, `{"error":"sources_changed"}`)
			return
		}
		f.verifying = false
		if hash != f.manifest.RawHash || count != f.manifest.RawBytes {
			f.terminal(f.manifest.RawHash, "raw_hash_mismatch")
			w.WriteHeader(409)
			_, _ = io.WriteString(w, `{"error":"raw_hash_mismatch"}`)
			return
		}
		f.whole = true
		f.respond(w, "verify_result", map[string]any{"rawHash": f.manifest.RawHash, "status": "pending", "wholeFile": "verified"})
	case "start":
		f.startCalls++
		if f.sourceLimit(w, "start") {
			return
		}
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
		if f.manifest.validate() != nil || f.manifest.RawHash != f.expected || !f.validSourceResults() {
			w.WriteHeader(400)
			return
		}
		for _, report := range f.reports {
			if report.Status == "raw_hash_mismatch" {
				f.terminal(report.RawHash, "raw_hash_mismatch")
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
					// The contract's refusal, byte for byte (score-publish fixtures).
					b, e := os.ReadFile(filepath.Join("testdata", "score-publish", "response-409-sources-unverified.json"))
					if e != nil {
						panic(e)
					}
					w.WriteHeader(409)
					_, _ = w.Write(b)
					return
				}
			}
		}
		if f.abandoned {
			// Today's start (0028:396-398): an existing pack row with
			// deleted_at set is a conflict until retention.
			f.abandonedConflicts++
			w.WriteHeader(409)
			_, _ = io.WriteString(w, `{"error":"upload_conflict"}`)
			return
		}
		if !f.started {
			f.starts++
			f.started = true
		}
		if f.reservedPack != nil && !bytes.Equal(f.reservedPack, body["pack"]) {
			w.WriteHeader(409)
			_, _ = io.WriteString(w, `{"error":"upload_conflict"}`)
			return
		}
		var pack PackManifest
		_ = json.Unmarshal(body["pack"], &pack)
		f.pack = pack
		f.packJSON = append([]byte{}, body["pack"]...)
		descriptor := func(target string, part int, o Object) Upload {
			key := packPartKey(target, part)
			state := "missing"
			url := f.server.URL + "/put/" + key
			if f.uploaded["/put/"+key] {
				state = "uploaded"
				url = ""
			}
			if f.confirmed[key] {
				state = "confirmed"
				url = ""
			}
			return Upload{Object: o, Part: part, Path: "/put/" + key, State: state, SignedURL: url}
		}
		// One descriptor per pack object (browse first, then fights), as the site
		// issues them. Part 0 keeps the historical "/put/pack" path.
		packUploads := []Upload{descriptor("pack", 0, pack.Browse)}
		for i, o := range pack.Fights {
			packUploads = append(packUploads, descriptor("pack", i+1, o.Object))
		}
		f.packParts = len(packUploads)
		draft := &DraftUpload{Path: "/put/draft", State: "missing", SignedURL: f.server.URL + "/put/draft", MaxBytes: 8 << 20}
		if f.uploaded["/put/draft"] {
			draft.State = "uploaded"
			draft.SignedURL = ""
		}
		f.respond(w, "start", Started{RawHash: f.expected, Status: "pending", Uploads: []Upload{descriptor("raw", 0, f.manifest.Parts[0].Object)}, PackUploads: packUploads, NightUpload: draft})
	case "confirm":
		var target string
		var part int
		_ = json.Unmarshal(body["target"], &target)
		_ = json.Unmarshal(body["part"], &part)
		f.confirmed[packPartKey(target, part)] = true
		f.respond(w, "confirm_"+target, map[string]any{"status": "pending"})
	case "finish":
		if f.finishBusy > 0 {
			f.finishBusy--
			w.WriteHeader(503)
			_, _ = io.WriteString(w, `{"error":"try_again"}`)
			return
		}
		var hash string
		_ = json.Unmarshal(body["rawHash"], &hash)
		if hash != f.manifest.RawHash {
			// The site's finish for a hash with no worker row (0028:616).
			w.WriteHeader(404)
			_, _ = io.WriteString(w, `{"error":"not_found"}`)
			return
		}
		packConfirmed := f.packParts > 0
		for i := 0; i < f.packParts; i++ {
			packConfirmed = packConfirmed && f.confirmed[packPartKey("pack", i)]
		}
		if !f.confirmed["raw"] || !packConfirmed || !f.uploaded["/put/draft"] {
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
		// Simulate server-side inline proof, then its internal finish RPC gate.
		// These are deliberately not extra fields accepted from the HTTP caller.
		if !f.whole {
			b := f.blobs["/put/raw/read"]
			z, err := gzip.NewReader(bytes.NewReader(b))
			if err != nil {
				w.WriteHeader(400)
				return
			}
			raw, err := io.ReadAll(io.LimitReader(z, f.manifest.RawBytes+1))
			_ = z.Close()
			if err != nil || sum(raw) != f.manifest.RawHash || int64(len(raw)) != f.manifest.RawBytes {
				w.WriteHeader(400)
				_, _ = io.WriteString(w, `{"error":"raw_hash_mismatch"}`)
				return
			}
			f.whole = true
		}
		f.verifiedRawHash = f.manifest.RawHash
		if !f.whole || f.verifiedRawHash != f.expected {
			w.WriteHeader(409)
			return
		}
		f.evaluations[f.night] = map[string]string{}
		for _, report := range f.reports {
			f.evaluations[f.night][report.RawHash] = report.Status
		}
		for _, source := range f.sources {
			allDropped := source.Role == "input"
			for _, id := range source.Manifest.NightIDs {
				allDropped = allDropped && f.evaluations[id][source.Manifest.RawHash] == "dropped"
			}
			if allDropped {
				f.terminal(source.Manifest.RawHash, "dropped")
			}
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

// packPartKey names an upload target's part: part 0 keeps the bare target
// ("raw", "pack"), later pack parts are "pack-<n>".
func packPartKey(target string, part int) string {
	if part == 0 {
		return target
	}
	return fmt.Sprintf("%s-%d", target, part)
}

// packUploaded returns the bytes the worker PUT for pack part i, if any.
func (f *fakeSite) packUploaded(i int) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.blobs["/put/"+packPartKey("pack", i)+"/read"]
}
func (f *fakeSite) terminal(hash, status string) {
	f.terminalStatus[hash] = status
	if f.terminalAt[hash].IsZero() {
		f.terminalAt[hash] = time.Now()
	}
}
func (f *fakeSite) validSourceResults() bool {
	if len(f.reports) != len(f.sources) || len(f.reports) > 201 {
		return false
	}
	seen := map[string]bool{}
	verified, mismatch := 0, false
	for _, r := range f.reports {
		if seen[r.RawHash] {
			return false
		}
		seen[r.RawHash] = true
		switch r.Status {
		case "verified":
			verified++
		case "raw_hash_mismatch":
			mismatch = true
		case "dropped":
		default:
			return false
		}
	}
	for _, source := range f.sources {
		if !seen[source.Manifest.RawHash] {
			return false
		}
	}
	return verified >= 2 || mismatch
}
func (f *fakeSite) sourceLimit(w http.ResponseWriter, stage string) bool {
	if len(f.sources) <= 201 && f.sourceLimitAt != stage {
		return false
	}
	f.limitReplies++
	f.ready = false // subsequent waiting discovery omits the over-cap night
	w.WriteHeader(409)
	_, _ = io.WriteString(w, `{"error":"source_limit"}`)
	return true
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
				// A pre-allocation failure now waits for durable night backoff.
				// Advance only that deadline; keep all boundary/idempotency checks.
				st, err := openState(c.StateDir)
				if err != nil {
					t.Fatal(err)
				}
				for id, failure := range st.failures {
					failure.NextRetry = time.Now().Add(-time.Second)
					st.failures[id] = failure
				}
				if err := st.saveFailures(); err != nil {
					t.Fatal(err)
				}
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

// An explicit RAID_WORKER_PACK_DIR override without this revision's pack still
// defers the merge with pack_writer_unavailable (no fallback to the pipeline).
func TestMissingPackFailsClosedAndFrozenDoesNothing(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	c := mergeConfig(t, f)
	c.PackDir = t.TempDir()
	_, e := Run(context.Background(), c, io.Discard)
	if e != ErrPackUnavailable || f.starts != 0 {
		t.Fatalf("%v starts=%d", e, f.starts)
	}
	f.ready = false
	if _, e = Run(context.Background(), c, io.Discard); e != nil || f.starts != 0 {
		t.Fatalf("%v starts=%d", e, f.starts)
	}
}
