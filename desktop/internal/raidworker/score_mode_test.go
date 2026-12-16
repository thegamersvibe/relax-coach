package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// fakeScore serves the score/* worker routes: site main a4a5d82's
// score/jobs, score/source, score/result (0035 semantics) and the S-C
// contract's score/night, score/publish, score/finish and (amended after
// review) score/release (testdata/score-publish/CONTRACT.md).
type fakeScore struct {
	jobs             []*fakeScoreJob
	leaseFor         time.Duration
	publishEnabled   bool
	restartSupported bool
	// restartMode is what S-C.2 restart does to the pending pack row
	// (restartDelete, the amended contract, when empty); see
	// restart_modes_test.go.
	restartMode string
	// sourceHashes is the night's source_hashes: the logs it already covers,
	// which score/publish refuses to see reported dropped.
	sourceHashes []string
	// stored is score/night's stored night file; nil answers {"night":null}.
	stored     []byte
	storedFrom string // "app" or "server"
	// loseLeaseAt expires the job's lease just before serving that route.
	loseLeaseAt   string
	prep          []byte // the prep excerpt issued with source 0 (raw bytes)
	prepGz        []byte // when set, the exact gzip object issued for prep (the app's)
	badPrep       bool   // issue a prep whose bytes differ from its manifest
	calls         map[string]int
	results       []map[string]any
	publishes     [][]byte
	publishBodies [][]byte // complete score/publish requests, including per-source results
	published     []byte   // the night file a successful finish stored
	keptApp       bool
	// limits records every score/jobs limit the worker sent.
	limits []int
	// siteSkew is the site clock's offset from the worker's.
	siteSkew time.Duration
	// releaseSupported serves score_release (amended S-C.2); false answers
	// 404, a site without it.
	releaseSupported bool
	releases         int
	// nightStatus, when set, answers score/night with that status and
	// nightBody (404/405 without the contract's body: no S-C.1 route).
	nightStatus int
	nightBody   []byte
	// nightGone answers score/night for that job 404 {"error":"not_found"}
	// (the contract's job-gone refusal).
	nightGone string
	// sourceLimit answers score/source 409 source_limit.
	sourceLimit bool
	// preps are prep excerpts issued per source index (prep is source 0's).
	preps map[int][]byte
	// onResult runs after each score/result.
	onResult func()
	// onLease runs after a score/jobs call that leased a job.
	onLease func()
	// sourceJob is the job of the latest score/source call.
	sourceJob string
	// hangAt holds that route's reply until the worker gives up on it.
	hangAt string
	// releaseRefusal, when set, answers score/release 409 with the contract
	// fixture of that name (job_started, release_limit): the job and its
	// lease are unchanged.
	releaseRefusal string
	// routeRefusal answers that route 409 with the contract fixture of that
	// code (response-409-<code>.json), byte for byte, once the lease checks
	// pass: nothing is written.
	routeRefusal map[string]string
}

type fakeScoreJob struct {
	id, night, raw string
	attempts       int
	status         string // queued, running, done, failed
	lastError      string
	leaseUntil     time.Time
	key            string // the attempt key score_publish issued
	pack           PackManifest
	nightObject    Object
}

func withScore(f *fakeSite, jobs int) *fakeScore {
	f.score = &fakeScore{leaseFor: 15 * time.Minute, calls: map[string]int{}, storedFrom: "app"}
	for i := 0; i < jobs; i++ {
		f.score.jobs = append(f.score.jobs, &fakeScoreJob{id: fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1), night: f.night, raw: f.sources[0].Manifest.RawHash, status: "queued"})
	}
	f.ready = false // no merge discovery: the score jobs are under test
	return f.score
}

func (f *fakeSite) scoreJob(id string) *fakeScoreJob {
	for _, j := range f.score.jobs {
		if j.id == id {
			return j
		}
	}
	return nil
}

func scoreError(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `{"error":"`+code+`"}`)
}

func (f *fakeSite) serveScore(w http.ResponseWriter, r *http.Request) {
	z := f.score
	route := r.URL.Path[strings.LastIndex(r.URL.Path, "/score/")+len("/score/"):]
	z.calls[route]++
	var body map[string]json.RawMessage
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		scoreError(w, 400, "invalid_control")
		return
	}
	allowed := map[string][]string{
		"jobs": {"limit"}, "source": {"jobId", "attempt"}, "night": {"jobId", "attempt"}, "finish": {"jobId", "attempt"}, "release": {"jobId", "attempt"},
		"result":  {"jobId", "attempt", "outcome", "error"},
		"publish": {"jobId", "attempt", "sourceSnapshot", "sourceResults", "night", "pack", "scored"},
	}[route]
	for k := range body {
		ok := false
		for _, a := range allowed {
			ok = ok || a == k
		}
		if !ok {
			scoreError(w, 400, "invalid_control")
			return
		}
	}
	if z.hangAt == route {
		<-r.Context().Done()
		return
	}
	now := time.Now().Add(z.siteSkew)
	if route == "release" && !z.releaseSupported {
		scoreError(w, 404, "not_found")
		return
	}
	if route == "jobs" {
		var limit int
		_ = json.Unmarshal(body["limit"], &limit)
		z.limits = append(z.limits, limit)
		if limit < 1 || limit > 10 {
			scoreError(w, 400, "invalid_control")
			return
		}
		for _, j := range z.jobs { // 0035:116-122 expiry sweep
			if j.status == "running" && !j.leaseUntil.After(now) {
				j.status, j.lastError = "queued", "lease_expired"
				if j.attempts >= 3 {
					j.status = "failed"
				}
			}
		}
		out := []map[string]any{}
		for _, j := range z.jobs {
			if len(out) < limit && j.status == "queued" && !j.leaseUntil.After(now) && j.attempts < 3 {
				j.status, j.attempts, j.leaseUntil = "running", j.attempts+1, now.Add(z.leaseFor)
				out = append(out, map[string]any{"jobId": j.id, "nightId": j.night, "rawHash": j.raw, "reason": "upload", "rulesRevision": nil, "attempt": j.attempts, "leaseUntil": j.leaseUntil.Format(time.RFC3339Nano)})
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"jobs": out, "leaseSeconds": int(z.leaseFor / time.Second)})
		if len(out) > 0 && z.onLease != nil {
			z.onLease()
		}
		return
	}
	var id string
	var attempt int
	_ = json.Unmarshal(body["jobId"], &id)
	_ = json.Unmarshal(body["attempt"], &attempt)
	j := f.scoreJob(id)
	if j == nil {
		scoreError(w, 404, "not_found")
		return
	}
	if z.loseLeaseAt == route {
		j.leaseUntil = now.Add(-time.Second)
	}
	if attempt < j.attempts {
		scoreError(w, 409, "stale_attempt")
		return
	}
	if j.status != "running" || attempt != j.attempts || !j.leaseUntil.After(now) {
		scoreError(w, 409, "lease_lost")
		return
	}
	if code := z.routeRefusal[route]; code != "" {
		b, e := os.ReadFile(filepath.Join("testdata", "score-publish", "response-409-"+strings.ReplaceAll(code, "_", "-")+".json"))
		if e != nil {
			panic(e)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(409)
		_, _ = w.Write(b)
		return
	}
	switch route {
	case "release":
		if z.releaseRefusal != "" {
			b, e := os.ReadFile(filepath.Join("testdata", "score-publish", "response-409-"+strings.ReplaceAll(z.releaseRefusal, "_", "-")+".json"))
			if e != nil {
				panic(e)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(409)
			_, _ = w.Write(b)
			return
		}
		// Back to queued, the attempt this lease counted handed back.
		j.status, j.attempts, j.leaseUntil = "queued", j.attempts-1, time.Time{}
		z.releases++
		json.NewEncoder(w).Encode(map[string]any{"jobId": j.id, "status": "released"})
	case "source":
		z.sourceJob = j.id
		if z.sourceLimit {
			scoreError(w, 409, "source_limit")
			return
		}
		sources := []map[string]any{}
		for i, s := range f.sources {
			src := map[string]any{"manifest": s.Manifest, "parts": s.Parts, "role": s.Role, "coverage": s.Coverage}
			prep := z.preps[i]
			if i == 0 && z.prep != nil {
				prep = z.prep
			}
			if prep != nil {
				gz := zip(prep)
				if i == 0 && z.prepGz != nil {
					gz = z.prepGz
				}
				blob := fmt.Sprintf("/prep/%d", i)
				f.blobs[blob] = gz
				object := Object{SHA256: sum(gz), Bytes: int64(len(gz))}
				if z.badPrep {
					object.SHA256 = sum([]byte("other"))
				}
				m := s.Manifest
				m.Prep = &PrepObject{Object: object, RawBytes: int64(len(prep))}
				src["manifest"] = m
				src["prep"] = Download{Object: object, Path: "raw/prep", SignedURL: f.server.URL + blob}
			}
			sources = append(sources, src)
		}
		json.NewEncoder(w).Encode(map[string]any{"job": map[string]any{"jobId": j.id, "nightId": j.night, "rawHash": j.raw, "reason": "upload", "rulesRevision": nil, "attempt": j.attempts, "leaseUntil": j.leaseUntil.Format(time.RFC3339Nano)}, "sources": sources, "sourceSnapshot": fakeSourceSnapshot, "expiresIn": 60})
	case "night":
		if z.nightGone == j.id {
			scoreError(w, 404, "not_found")
			return
		}
		if z.nightStatus != 0 {
			w.WriteHeader(z.nightStatus)
			_, _ = w.Write(z.nightBody)
			return
		}
		if z.stored == nil {
			json.NewEncoder(w).Encode(map[string]any{"night": nil})
			return
		}
		var file map[string]any
		_ = json.Unmarshal(z.stored, &file)
		json.NewEncoder(w).Encode(map[string]any{"night": map[string]any{"contentHash": file["contentHash"], "scoredBy": z.storedFrom, "bytes": len(z.stored), "file": file}})
	case "publish":
		if !z.publishEnabled {
			scoreError(w, 403, "publish_disabled")
			return
		}
		// sourceSnapshot must be the one score/source issued (CONTRACT.md,
		// #177): missing or different is 409 sources_changed. Nothing is stored.
		var snapshot string
		if json.Unmarshal(body["sourceSnapshot"], &snapshot) != nil || snapshot != fakeSourceSnapshot {
			scoreFixtureError(w, "sources_changed")
			return
		}
		// sourceResults is required (CONTRACT.md, amended 0043): missing or
		// malformed is 400 invalid_control; not exactly the issued set with
		// one verified source, or a baseline or a log the night covers
		// reported dropped, is 409 sources_unverified. Nothing is stored.
		if code := checkSourceResults(body["sourceResults"], f.sources, z.sourceHashes); code != "" {
			scoreFixtureError(w, code)
			return
		}
		request, _ := json.Marshal(body)
		z.publishBodies = append(z.publishBodies, request)
		z.publishes = append(z.publishes, append([]byte{}, body["pack"]...))
		var night struct {
			SHA256          string
			Bytes, RawBytes int64
		}
		_ = json.Unmarshal(body["night"], &night)
		var pack PackManifest
		_ = json.Unmarshal(body["pack"], &pack)
		j.key, j.pack, j.nightObject = fmt.Sprintf("k%d", j.attempts), pack, Object{SHA256: night.SHA256, Bytes: night.Bytes}
		base := "/put/score/" + j.id + "/" + j.key + "/"
		slot := func(name string) (string, string, string) {
			if f.uploaded[base+name] {
				return base + name, "uploaded", ""
			}
			return base + name, "missing", f.server.URL + base + name
		}
		np, ns, nu := slot("night")
		uploads := []map[string]any{}
		objects := []Object{pack.Browse}
		for _, o := range pack.Fights {
			objects = append(objects, o.Object)
		}
		for i, o := range objects {
			p, s, u := slot(fmt.Sprintf("pack-%d", i))
			d := map[string]any{"sha256": o.SHA256, "bytes": o.Bytes, "part": i, "path": p, "state": s}
			if u != "" {
				d["signedUrl"] = u
			}
			uploads = append(uploads, d)
		}
		nightUpload := map[string]any{"path": np, "state": ns, "maxBytes": 8 << 20}
		if nu != "" {
			nightUpload["signedUrl"] = nu
		}
		json.NewEncoder(w).Encode(map[string]any{"jobId": j.id, "attempt": j.attempts, "attemptKey": "0b7e5c2a-9d14-4c3e-8f6a-1e2d3c4b5a69", "nightUpload": nightUpload, "packUploads": uploads, "expiresIn": 7200})
	case "finish":
		if !z.publishEnabled {
			scoreError(w, 403, "publish_disabled")
			return
		}
		base := "/put/score/" + j.id + "/" + j.key + "/"
		gz := f.blobs[base+"night/read"]
		if j.key == "" || gz == nil || sum(gz) != j.nightObject.SHA256 {
			scoreError(w, 409, "parts_pending")
			return
		}
		for i := 0; i <= len(j.pack.Fights); i++ {
			if !f.uploaded[base+fmt.Sprintf("pack-%d", i)] {
				scoreError(w, 409, "parts_pending")
				return
			}
		}
		var file struct{ NightID, ContentHash string }
		raw := gunzipBytes(gz)
		if json.Unmarshal(raw, &file) != nil || file.ContentHash != j.pack.Revision {
			scoreError(w, 422, "night_invalid")
			return
		}
		if file.NightID != j.night {
			scoreError(w, 409, "night_identity")
			return
		}
		outcome := "published"
		if z.keptApp {
			outcome = "kept_app_night"
		} else {
			z.published = raw
		}
		j.status, j.leaseUntil = "done", time.Time{}
		json.NewEncoder(w).Encode(map[string]any{"jobId": j.id, "status": "done", "outcome": outcome, "nightId": j.night, "contentHash": file.ContentHash})
	case "result":
		var outcome, code string
		_ = json.Unmarshal(body["outcome"], &outcome)
		_ = json.Unmarshal(body["error"], &code)
		z.results = append(z.results, map[string]any{"jobId": id, "attempt": attempt, "outcome": outcome, "error": code})
		if outcome == "done" {
			j.status = "done"
		} else if j.attempts >= 3 {
			j.status, j.lastError = "failed", code
		} else {
			j.status, j.lastError = "queued", code // keeps lease_until (0035:202-203)
		}
		json.NewEncoder(w).Encode(map[string]any{"jobId": j.id, "status": j.status, "attempts": j.attempts})
		if z.onResult != nil {
			z.onResult()
		}
	}
}

func gunzipBytes(b []byte) []byte {
	var out bytes.Buffer
	z, e := gzip.NewReader(bytes.NewReader(b))
	if e != nil {
		return nil
	}
	_, _ = io.Copy(&out, z)
	return out.Bytes()
}

func scoreConfig(t *testing.T, f *fakeSite, mode string) Config {
	t.Helper()
	c := configFor(t, f.server.URL)
	c.RulesDir = "../../../rules/raid"
	c.ScoreMode = mode
	c.Budget = 10 * time.Minute // above scoreStartFloor: score jobs are leased
	return c
}

// storedNight is the app night for the fixture's night (what an officer's app
// saved): the engine's night of the full log's night segment.
func storedNight(t *testing.T, raw []byte) []byte {
	t.Helper()
	analyses, e := Analyze(context.Background(), bytes.NewReader(syntheticNightSegment(t, raw)), rules(t))
	if e != nil || len(analyses) != 1 {
		t.Fatal(e)
	}
	return analyses[0].Night.Bytes
}

// fixtureNames are every player, boss and zone name in the synthetic logs.
var fixtureNames = []string{"SampleA", "TestRealm", "Practice Keeper", "Practice Bolt", "Synthetic Hall", "Synthetic Recorder"}

func readShadow(t *testing.T, c Config, night string) (diff map[string]any, raw []byte) {
	t.Helper()
	raw, e := os.ReadFile(filepath.Join(c.StateDir, "shadow", night, "diff.json"))
	if e != nil {
		t.Fatal("no shadow diff:", e)
	}
	if json.Unmarshal(raw, &diff) != nil {
		t.Fatal("diff is not JSON")
	}
	return diff, raw
}

func TestScoreModeConfig(t *testing.T) {
	base := map[string]string{"RAID_WORKER_SITE_URL": "https://example.invalid", "RAID_WORKER_TOKEN_FILE": "/t", "RAID_WORKER_STATE_DIR": "/s"}
	for value, want := range map[string]string{"": ScoreOff, "off": ScoreOff, "shadow": ScoreShadow, "publish": ScorePublish, "on": "", "Shadow": ""} {
		env := map[string]string{"RAID_WORKER_SCORE_MODE": value}
		c, e := FromEnv(func(k string) string {
			if v, ok := env[k]; ok {
				return v
			}
			return base[k]
		})
		if want == "" {
			if e != ErrConfig {
				t.Fatalf("%q accepted", value)
			}
			continue
		}
		if e != nil || c.ScoreMode != want {
			t.Fatalf("%q: %q %v", value, c.ScoreMode, e)
		}
	}
}

// off is today's worker: verify and merge exactly as before, no score route
// called, no job leased, the summary unchanged, even with jobs queued.
func TestScoreModeOffIsTodaysWorker(t *testing.T) {
	full, thin := syntheticLog(t, true, false), syntheticLog(t, false, false)
	run := func(mode string, queue bool) (*fakeSite, Summary, []byte) {
		f := newFakeSite(t, full, thin)
		if queue {
			withScore(f, 2)
			f.ready = true // merge discovery stays on
		}
		c := mergeConfig(t, f)
		c.ScoreMode = mode
		var out bytes.Buffer
		s, e := Run(context.Background(), c, &out)
		if e != nil {
			t.Fatal(e)
		}
		return f, s, out.Bytes()
	}
	today, todaySummary, todayOut := run("", false)
	for _, mode := range []string{"", ScoreOff} {
		f, s, out := run(mode, true)
		if !equalPaths(today.paths, f.paths) || s.Merged != todaySummary.Merged || s.Score != nil || !bytes.Equal(todayOut, out) {
			t.Fatalf("mode %q differs from today:\n%v\n%v\n%s\n%s", mode, today.paths, f.paths, todayOut, out)
		}
		for _, j := range f.score.jobs {
			if j.status != "queued" || j.attempts != 0 {
				t.Fatalf("mode %q leased a job: %+v", mode, *j)
			}
		}
		if len(f.score.calls) != 0 {
			t.Fatalf("mode %q called score routes: %v", mode, f.score.calls)
		}
	}
}

// equalPaths compares request paths, ignoring per-run signed upload paths.
func equalPaths(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestScoreShadowWritesNameFreeDiffAndNeverPublishes(t *testing.T) {
	full := syntheticLog(t, true, false)
	f := newFakeSite(t, full)
	z := withScore(f, 1)
	// The stored app night differs in one player's fields and one top field.
	var stored map[string]any
	if json.Unmarshal(storedNight(t, full), &stored) != nil {
		t.Fatal("stored night")
	}
	players := stored["players"].(map[string]any)
	if len(players) == 0 {
		t.Fatal("fixture night has no players")
	}
	for name, p := range players {
		p.(map[string]any)["class"] = "SAMPLE_CLASS_CHANGED"
		p.(map[string]any)["SampleExtraField"] = name
	}
	stored["configVersion"] = "app-config"
	z.stored, _ = json.Marshal(stored)
	c := scoreConfig(t, f, ScoreShadow)
	var out bytes.Buffer
	s, e := Run(context.Background(), c, &out)
	if e != nil {
		t.Fatal(e, out.String())
	}
	if z.calls["publish"] != 0 || z.calls["finish"] != 0 || f.puts != 0 {
		t.Fatalf("shadow published: %v puts=%d", z.calls, f.puts)
	}
	if len(z.results) != 1 || z.results[0]["outcome"] != "done" || z.jobs[0].status != "done" {
		t.Fatalf("shadow did not settle done: %v", z.results)
	}
	if s.Score == nil || s.Score.Mode != ScoreShadow || s.Score.Shadowed != 1 || s.Score.Done != 1 {
		t.Fatalf("summary: %+v", s.Score)
	}
	diff, raw := readShadow(t, c, f.night)
	if diff["stored"] != "present" || diff["equal"] != false || diff["differences"].(float64) < 3 {
		t.Fatalf("diff: %s", raw)
	}
	paths := map[string]bool{}
	for _, p := range diff["paths"].([]any) {
		paths[p.(map[string]any)["path"].(string)] = true
	}
	if !paths["configVersion"] || !paths["players.*.class"] || !paths["players.*.*"] {
		t.Fatalf("paths: %s", raw)
	}
	for _, name := range append(fixtureNames, "SAMPLE_CLASS_CHANGED", "SampleExtraField", "app-config") {
		if bytes.Contains(raw, []byte(name)) {
			t.Fatalf("diff leaks %q: %s", name, raw)
		}
	}
	for _, file := range []string{"night.json.gz", "pack/manifest.json", "pack/browse.json.gz"} {
		if _, e := os.Stat(filepath.Join(c.StateDir, "shadow", f.night, file)); e != nil {
			t.Fatal("shadow artefact missing:", file)
		}
	}
	// Equal nights give equal true and no paths.
	f2 := newFakeSite(t, full)
	z2 := withScore(f2, 1)
	z2.stored = storedNight(t, full)
	c2 := scoreConfig(t, f2, ScoreShadow)
	if _, e := Run(context.Background(), c2, io.Discard); e != nil {
		t.Fatal(e)
	}
	if d, raw := readShadow(t, c2, f2.night); d["equal"] != true || d["differences"].(float64) != 0 {
		t.Fatalf("equal nights: %s", raw)
	}
}

// No stored night to compare is still a done shadow (plan A3), noted
// no_published_night in the summary; never a failed job.
func TestScoreShadowWithoutStoredNightSettlesDone(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false))
	z := withScore(f, 1)
	c := scoreConfig(t, f, ScoreShadow)
	s, e := Run(context.Background(), c, io.Discard)
	if e != nil {
		t.Fatal(e)
	}
	if len(z.results) != 1 || z.results[0]["outcome"] != "done" || z.jobs[0].status != "done" || z.calls["publish"] != 0 {
		t.Fatalf("results: %v calls: %v", z.results, z.calls)
	}
	if s.Score.Done != 1 || s.Score.Failed != 0 || len(s.Score.Jobs) != 1 || s.Score.Jobs[0].Code != "no_published_night" {
		t.Fatalf("summary: %+v", s.Score)
	}
	if d, raw := readShadow(t, c, f.night); d["stored"] != "none" {
		t.Fatalf("diff: %s", raw)
	}
}

func TestScorePublishPublishesThroughFinish(t *testing.T) {
	full := syntheticLog(t, true, false)
	f := newFakeSite(t, full)
	z := withScore(f, 1)
	z.publishEnabled = true
	var out bytes.Buffer
	s, e := Run(context.Background(), scoreConfig(t, f, ScorePublish), &out)
	if e != nil {
		t.Fatal(e, out.String())
	}
	if z.calls["night"] != 0 || z.calls["finish"] != 1 || len(z.results) != 0 || z.jobs[0].status != "done" || z.published == nil {
		t.Fatalf("publish: calls=%v results=%v status=%s", z.calls, z.results, z.jobs[0].status)
	}
	if !bytes.Equal(z.published, storedNight(t, full)) {
		t.Fatal("published night differs from the app night of the same log")
	}
	var pack PackManifest
	if json.Unmarshal(z.publishes[0], &pack) != nil || pack.FormatVersion != 2 || pack.Extras == nil {
		t.Fatalf("pack: %s", z.publishes[0])
	}
	if s.Score.Published != 1 || s.Score.Done != 1 {
		t.Fatalf("summary: %+v", s.Score)
	}
	// kept_app_night is done, not a failure.
	f2 := newFakeSite(t, full)
	z2 := withScore(f2, 1)
	z2.publishEnabled, z2.keptApp = true, true
	s2, e := Run(context.Background(), scoreConfig(t, f2, ScorePublish), io.Discard)
	if e != nil || s2.Score.KeptApp != 1 || z2.jobs[0].status != "done" || len(z2.results) != 0 {
		t.Fatalf("kept_app_night: %+v %v", s2.Score, e)
	}
}

// publish_disabled stops the score step for the run: the job is not settled
// and no other job is leased. The job was started (score/source), so it is
// never released (B3): its lease runs out, with or without score_release.
func TestScorePublishDisabledStopsNotSettled(t *testing.T) {
	for _, release := range []bool{true, false} {
		f := newFakeSite(t, syntheticLog(t, true, false))
		z := withScore(f, 2)
		z.releaseSupported = release
		s, e := Run(context.Background(), scoreConfig(t, f, ScorePublish), io.Discard)
		if e != nil {
			t.Fatal("publish_disabled is not an auth failure:", e)
		}
		if f.puts != 0 || z.calls["finish"] != 0 || len(z.results) != 0 || s.Score.Failed != 0 {
			t.Fatalf("disabled: puts=%d calls=%v results=%v", f.puts, z.calls, z.results)
		}
		if z.calls["jobs"] != 1 || z.calls["publish"] != 1 || len(s.Score.Jobs) != 1 || s.Score.Jobs[0].Code != "publish_disabled" || z.jobs[1].attempts != 0 {
			t.Fatalf("summary: %+v calls %v", s.Score, z.calls)
		}
		if z.calls["release"] != 0 || z.jobs[0].status != "running" || s.Score.Jobs[0].Outcome != "left" || s.Score.Released != 0 {
			t.Fatalf("a started job was released: %+v %+v", *z.jobs[0], s.Score)
		}
	}
}

func TestScoreLeaseLostPublishesNothing(t *testing.T) {
	full := syntheticLog(t, true, false)
	for _, at := range []string{"source", "publish", "finish"} {
		t.Run(at, func(t *testing.T) {
			f := newFakeSite(t, full)
			z := withScore(f, 1)
			z.publishEnabled, z.loseLeaseAt = true, at
			s, e := Run(context.Background(), scoreConfig(t, f, ScorePublish), io.Discard)
			if e != nil {
				t.Fatal(e)
			}
			if z.published != nil || len(z.results) != 0 || z.jobs[0].status != "running" {
				t.Fatalf("lease lost at %s: published=%t results=%v status=%s", at, z.published != nil, z.results, z.jobs[0].status)
			}
			if at != "finish" && f.puts != 0 {
				t.Fatalf("lease lost at %s, still uploaded %d objects", at, f.puts)
			}
			if at == "finish" && z.calls["finish"] != 1 {
				t.Fatal("finish retried after lease_lost")
			}
			if s.Score.LeaseLost != 1 {
				t.Fatalf("summary: %+v", s.Score)
			}
		})
	}
	// A lease the worker already sees expired is not used for any call.
	f := newFakeSite(t, full)
	z := withScore(f, 1)
	z.publishEnabled, z.leaseFor, z.releaseSupported = true, time.Second, true
	if _, e := Run(context.Background(), scoreConfig(t, f, ScorePublish), io.Discard); e != ErrRetry {
		t.Fatal(e)
	}
	if z.calls["source"] != 0 || z.calls["publish"] != 0 || f.puts != 0 || len(z.results) != 0 || z.calls["release"] != 1 {
		t.Fatalf("used an expiring lease: %v", z.calls)
	}
}

func TestScoreThirdAttemptFails(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false))
	z := withScore(f, 1)
	z.stored = storedNight(t, syntheticLog(t, true, false))
	defer func(b func(io.ReadSeeker, []byte, cfg.Config, pipeline.Options) ([]pipeline.Night, error)) {
		buildNights = b
	}(buildNights)
	buildNights = func(io.ReadSeeker, []byte, cfg.Config, pipeline.Options) ([]pipeline.Night, error) {
		return nil, errors.New("synthetic pack failure")
	}
	c := scoreConfig(t, f, ScoreShadow)
	want := []string{"queued", "queued", "failed"}
	for i, status := range want {
		if _, e := Run(context.Background(), c, io.Discard); e != nil {
			t.Fatal(e)
		}
		j := z.jobs[0]
		if j.status != status || j.attempts != i+1 || j.lastError != "pack_build_failed" {
			t.Fatalf("attempt %d: %+v", i+1, *j)
		}
		j.leaseUntil = time.Now().Add(-time.Second) // the kept lease ends
	}
	before := z.calls["source"]
	if _, e := Run(context.Background(), c, io.Discard); e != nil || z.calls["source"] != before {
		t.Fatalf("a failed job was leased again: %v %v", z.calls, e)
	}
}

func TestScoreComposesTwoOrMoreSources(t *testing.T) {
	full, thin := syntheticLog(t, true, false), syntheticLog(t, false, false)
	for _, mode := range []string{ScoreShadow, ScorePublish} {
		t.Run(mode, func(t *testing.T) {
			f := newFakeSite(t, full, thin)
			z := withScore(f, 1)
			z.publishEnabled = true
			z.stored = storedNight(t, full)
			c := scoreConfig(t, f, mode)
			if _, e := Run(context.Background(), c, io.Discard); e != nil {
				t.Fatal(e)
			}
			if mode == ScoreShadow {
				if d, raw := readShadow(t, c, f.night); d["equal"] != true || d["sources"].(float64) != 2 {
					t.Fatalf("composition: %s", raw)
				}
				return
			}
			if !bytes.Equal(z.published, storedNight(t, full)) {
				t.Fatal("published composition is not the complete night")
			}
		})
	}
}

func TestScorePrepPresentOrAbsent(t *testing.T) {
	full := syntheticLog(t, true, false)
	defer func(b func(io.ReadSeeker, []byte, cfg.Config, pipeline.Options) ([]pipeline.Night, error)) {
		buildNights = b
	}(buildNights)
	var got [][]byte
	real := buildNights
	buildNights = func(r io.ReadSeeker, prep []byte, c cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
		got = append(got, prep)
		return real(r, prep, c, o)
	}
	excerpt := []byte("RelaxRaidDB = {\n}\n")
	for _, tc := range []struct {
		name string
		prep []byte
		bad  bool
	}{{"absent", nil, false}, {"present", excerpt, false}, {"corrupt", excerpt, true}} {
		t.Run(tc.name, func(t *testing.T) {
			got = nil
			f := newFakeSite(t, full)
			z := withScore(f, 1)
			z.stored, z.prep, z.badPrep = storedNight(t, full), tc.prep, tc.bad
			c := scoreConfig(t, f, ScoreShadow)
			if _, e := Run(context.Background(), c, io.Discard); e != nil {
				t.Fatal(e)
			}
			if tc.bad {
				if len(got) != 0 || len(z.results) != 1 || z.results[0]["error"] != "part_integrity_failed" {
					t.Fatalf("corrupt prep: built=%d results=%v", len(got), z.results)
				}
				return
			}
			if len(got) != 1 || !bytes.Equal(got[0], tc.prep) || (tc.prep == nil) != (got[0] == nil) {
				t.Fatalf("prep given to the pipeline: %q", got)
			}
			d, raw := readShadow(t, c, f.night)
			if d["prep"] != (tc.prep != nil) || len(z.results) != 1 || z.results[0]["outcome"] != "done" {
				t.Fatalf("prep %s: %s %v", tc.name, raw, z.results)
			}
		})
	}
}

// D1: a pending publication journaled by another worker build is restarted
// and rebuilt on resume, never left to answer upload_conflict.
func TestResumeOtherBuildPublicationIsRebuilt(t *testing.T) {
	full, thin := syntheticLog(t, true, false), syntheticLog(t, false, false)
	for _, tc := range []struct {
		name, entry string
		restart     bool
	}{
		{"older_engine", `{"nightId":"%s","runs":1,"engine":"raid-worker-old"}`, true},
		{"entry_without_engine", `{"nightId":"%s","runs":1}`, true},
		{"site_without_restart", `{"nightId":"%s","runs":1,"engine":"raid-worker-old"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSite(t, full, thin)
			f.score = &fakeScore{calls: map[string]int{}, restartSupported: tc.restart}
			// The old build's start reached the site: a pending merged row
			// with its own pack, nothing confirmed.
			f.manifest.RawHash = f.expected
			f.reservedPack = []byte(`{"formatVersion":2,"revision":"old"}`)
			f.started = true
			if !tc.restart {
				f.ready = false // the night's next merge is waiting's, not resume's
			}
			c := mergeConfig(t, f)
			c.PackDir = ""
			os.MkdirAll(c.StateDir, 0700)
			journal := fmt.Sprintf(`{"%s":`+tc.entry+`}`, f.expected, f.night)
			if e := os.WriteFile(filepath.Join(c.StateDir, "pending.json"), []byte(journal), 0600); e != nil {
				t.Fatal(e)
			}
			s, e := Run(context.Background(), c, io.Discard)
			pending, _ := os.ReadFile(filepath.Join(c.StateDir, "pending.json"))
			if tc.restart {
				if e != nil || f.restarts != 1 || s.Merged != 1 || f.finishes != 1 || string(pending) != "{}" {
					t.Fatalf("not rebuilt: %v restarts=%d %+v pending=%s", e, f.restarts, s, pending)
				}
				return
			}
			// Without S-C.2 the stale entry is dropped (never kept to fail
			// upload_conflict on every run); the night re-queues through waiting.
			if string(pending) != "{}" || len(s.Retired) != 1 || s.Retired[0].Reason != "publication_stale" || f.restarts != 0 {
				t.Fatalf("stale entry kept: %v pending=%s %+v", e, pending, s.Retired)
			}
		})
	}
	// The same build under the same config resumes as before: no restart.
	f := newFakeSite(t, full, thin)
	f.score = &fakeScore{calls: map[string]int{}, restartSupported: true}
	f.manifest.RawHash = f.expected
	f.started = true
	c := mergeConfig(t, f)
	c.PackDir = ""
	os.MkdirAll(c.StateDir, 0700)
	journal := fmt.Sprintf(`{"%s":{"nightId":"%s","runs":1,"engine":%q,"config":%q}}`, f.expected, f.night, Version, builtInConfig)
	if e := os.WriteFile(filepath.Join(c.StateDir, "pending.json"), []byte(journal), 0600); e != nil {
		t.Fatal(e)
	}
	if s, e := Run(context.Background(), c, io.Discard); e != nil || f.restarts != 0 || s.Merged != 1 {
		t.Fatalf("same build: %v restarts=%d %+v", e, f.restarts, s)
	}
}

// New journal entries record the build that made them.
func TestPendingEntryRecordsEngine(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	f.failAt = "finish"
	c := mergeConfig(t, f)
	_, _ = Run(context.Background(), c, io.Discard)
	b, e := os.ReadFile(filepath.Join(c.StateDir, "pending.json"))
	var journal map[string]publication
	if e != nil || json.Unmarshal(b, &journal) != nil || len(journal) != 1 {
		t.Fatalf("journal: %s %v", b, e)
	}
	for _, entry := range journal {
		if entry.Engine != Version || entry.Engine == "" {
			t.Fatalf("entry engine %q, want %q", entry.Engine, Version)
		}
	}
}

// checkSourceResults is the live site's sourceResults check at score_publish
// (CONTRACT.md, amended 0043): "" when the body's sourceResults is one
// {rawHash, status} per issued source with at least one verified, no merged
// input (a baseline) dropped and no log the night already covers (covered,
// its source_hashes) dropped, else the refusal code.
func checkSourceResults(raw json.RawMessage, issued []Source, covered []string) string {
	var results []map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &results) != nil || len(results) == 0 {
		return "invalid_control"
	}
	want, merged, night := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, s := range issued {
		want[s.Manifest.RawHash] = true
		merged[s.Manifest.RawHash] = merged[s.Manifest.RawHash] || s.Role == "baseline"
	}
	for _, h := range covered {
		night[h] = true
	}
	got, verified, keepsCovered := map[string]bool{}, false, true
	for _, r := range results {
		var hash, status string
		if len(r) != 2 || json.Unmarshal(r["rawHash"], &hash) != nil || json.Unmarshal(r["status"], &status) != nil || !validHash(hash) {
			return "invalid_control"
		}
		switch status {
		case "verified":
			verified = true
		case "dropped":
			keepsCovered = keepsCovered && !merged[hash] && !night[hash]
		default:
			return "invalid_control"
		}
		if got[hash] || !want[hash] {
			return "sources_unverified"
		}
		got[hash] = true
	}
	if len(got) != len(want) || !verified || !keepsCovered {
		return "sources_unverified"
	}
	return ""
}

// scoreFixtureError answers with the contract's refusal fixture for code, byte
// for byte: 400 invalid_control or 409 <code>.
// fakeSourceSnapshot is the sourceSnapshot the fake's score/source issues;
// score/publish refuses any other (#177).
var fakeSourceSnapshot = sum([]byte("snapshot"))

func scoreFixtureError(w http.ResponseWriter, code string) {
	status, name := 409, "response-409-"+strings.ReplaceAll(code, "_", "-")+".json"
	if code == "invalid_control" {
		status, name = 400, "response-400-invalid-control.json"
	}
	b, e := os.ReadFile(filepath.Join("testdata", "score-publish", name))
	if e != nil {
		panic(e)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}
