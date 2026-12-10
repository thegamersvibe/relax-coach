package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Score modes (RAID_WORKER_SCORE_MODE). off leases no score job: the worker
// verifies and merges exactly as before. shadow scores each leased job, keeps
// the night, its pack and a name-free field diff against the stored night in
// the state dir, and settles the job; it never publishes. publish scores and
// publishes through the S-C routes (score_publish, score_finish).
const (
	ScoreOff     = "off"
	ScoreShadow  = "shadow"
	ScorePublish = "publish"
)

// scoreLeaseMargin: a call is made only while the lease has at least this long
// left, so no write lands after the site could hand the job to another worker.
const scoreLeaseMargin = 30 * time.Second

// scoreNightMaxBytes bounds score/night's reply: the stored night (32 MiB,
// NIGHT_MAX_DECOMPRESSED_BYTES) and its small envelope.
const scoreNightMaxBytes = 32<<20 + 64<<10

// prepMaxBytes is the site's PREP_MAX_BYTES and PREP_MAX_RAW_BYTES.
const prepMaxBytes = 1 << 20

// Score job codes the worker sends to score/result (see WORKER.md).
var (
	errLeaseLost         = errors.New("lease_lost")
	errPublishDisabled   = errors.New("publish_disabled")
	errSuperseded        = errors.New("superseded")
	errNoPublishedNight  = errors.New("no_published_night")
	errStoredUnavailable = errors.New("stored_night_unavailable")
	errNightTooLarge     = errors.New("night_too_large")
	errNightInvalid      = errors.New("night_invalid")
	errScoreIdentity     = errors.New("night_identity")
	errNoSources         = errors.New("no_sources")
)

var (
	jobIDShape     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	scoreCodeShape = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	// A diff path component is kept only when it is a field name; anything
	// else (a player, boss or zone name, a realm, an id) is written as *.
	fieldShape = regexp.MustCompile(`^[a-z][A-Za-z0-9_]{0,47}$`)
)

// ScoreJob is one leased score job (site raidScoreJobs.ts JobSchema).
type ScoreJob struct {
	JobID         string    `json:"jobId"`
	NightID       string    `json:"nightId"`
	RawHash       string    `json:"rawHash"`
	Reason        string    `json:"reason"`
	RulesRevision *int64    `json:"rulesRevision"`
	Attempt       int       `json:"attempt"`
	LeaseUntil    time.Time `json:"leaseUntil"`
	// deadline is the earlier of leaseUntil and the lease length counted on
	// the worker's own clock from the lease request (skew cannot extend it).
	deadline time.Time
}

// ScoreJobResult is one job's line in the run summary: identities and codes.
type ScoreJobResult struct {
	JobID   string `json:"jobId"`
	NightID string `json:"nightId"`
	Attempt int    `json:"attempt"`
	Outcome string `json:"outcome"`
	Code    string `json:"code,omitempty"`
}

// ScoreSummary is the score step of a run (absent when the mode is off).
type ScoreSummary struct {
	Mode      string           `json:"mode"`
	Leased    int              `json:"leased"`
	Done      int              `json:"done"`
	Failed    int              `json:"failed"`
	Published int              `json:"published"`
	KeptApp   int              `json:"kept_app_night"`
	Shadowed  int              `json:"shadowed"`
	LeaseLost int              `json:"lease_lost"`
	Jobs      []ScoreJobResult `json:"jobs,omitempty"`
}

type scoreSource struct {
	Job            ScoreJob `json:"job"`
	Sources        []Source `json:"sources"`
	SourceSnapshot string   `json:"sourceSnapshot"`
}

// runScoreJobs leases up to slots score jobs and scores each in turn. It
// returns only run-level errors (auth, local state, the run budget, a site
// without the score queue); every job error is settled on the job or left to
// its lease.
func (c *client) runScoreJobs(ctx context.Context, conf Config, st *state, s *Summary, slots int) error {
	if conf.ScoreMode != ScoreShadow && conf.ScoreMode != ScorePublish {
		return nil
	}
	sum := &ScoreSummary{Mode: conf.ScoreMode}
	s.Score = sum
	if slots <= 0 {
		return nil
	}
	var leased struct {
		Jobs         []ScoreJob `json:"jobs"`
		LeaseSeconds int        `json:"leaseSeconds"`
	}
	at := time.Now()
	if e := c.scoreRequest(ctx, "jobs", map[string]any{"limit": min(slots, 10)}, &leased, maxControlReplyBytes); e != nil {
		if e == errNotFound {
			return ErrProtocol // no score queue on this site: a misconfigured mode
		}
		return e
	}
	if len(leased.Jobs) > min(slots, 10) || leased.LeaseSeconds < 1 {
		return ErrProtocol
	}
	for i := range leased.Jobs {
		j := &leased.Jobs[i]
		if !jobIDShape.MatchString(j.JobID) || !validHash(j.NightID) || !validHash(j.RawHash) || j.Attempt < 1 || j.Attempt > 3 || j.LeaseUntil.IsZero() {
			return ErrProtocol
		}
		j.deadline = at.Add(time.Duration(leased.LeaseSeconds) * time.Second)
		if j.LeaseUntil.Before(j.deadline) {
			j.deadline = j.LeaseUntil
		}
	}
	sum.Leased = len(leased.Jobs)
	for i := range leased.Jobs {
		j := &leased.Jobs[i]
		outcome, e := c.scoreJob(ctx, conf, st, s, j)
		line := ScoreJobResult{JobID: j.JobID, NightID: j.NightID, Attempt: j.Attempt, Outcome: outcome}
		if outcome == "shadow" {
			sum.Shadowed++
		}
		switch {
		case e == nil:
			sum.Done++
			switch outcome {
			case "published":
				sum.Published++
			case "kept_app_night":
				sum.KeptApp++
			}
		case e == ErrAuth || e == ErrLocal:
			return e
		case e == errLeaseLost:
			sum.LeaseLost++
			line.Outcome = "lease_lost"
		case ctx.Err() != nil || e == ErrBudget:
			line.Outcome = "budget"
			sum.Jobs = append(sum.Jobs, line)
			return ErrBudget
		case e == errNotFound || e == errSuperseded || e == ErrRetry || e == ErrTransfer:
			// Gone, settled by the site, or transient: the lease runs out and
			// 0035 queues the job again.
			line.Outcome, line.Code = "left", scoreCode(e)
		default:
			line.Outcome, line.Code = "failed", scoreCode(e)
			if se := c.settle(ctx, j, "failed", line.Code); se != nil {
				if se == ErrAuth {
					return se
				}
				if se == errLeaseLost {
					sum.LeaseLost++
				}
				line.Outcome = "left"
			} else {
				sum.Failed++
			}
		}
		sum.Jobs = append(sum.Jobs, line)
		if e == errPublishDisabled {
			break // the switch is off: process no more, the rest keep their leases
		}
	}
	return nil
}

// scoreCode is the fixed failure code of a job error.
func scoreCode(e error) string {
	switch e {
	case ErrNightIdentity, ErrTrimDifference, errScoreIdentity:
		return "night_identity"
	case errPartsPending:
		return ErrTransfer.Error()
	}
	if c := e.Error(); scoreCodeShape.MatchString(c) && c != "lease_expired" && c != "expired_superseded" && c != "superseded" {
		return c
	}
	return ErrRetry.Error()
}

func (c *client) settle(ctx context.Context, j *ScoreJob, outcome, code string) error {
	body := map[string]any{"jobId": j.JobID, "attempt": j.Attempt, "outcome": outcome}
	if outcome == "failed" {
		body["error"] = code
	}
	var r struct {
		JobID string `json:"jobId"`
	}
	if e := c.scoreCall(ctx, j, "result", body, &r, maxControlReplyBytes); e != nil {
		return e
	}
	if r.JobID != j.JobID {
		return ErrProtocol
	}
	return nil
}

// scoreJob scores one leased job. The outcome is "shadow" (also with the
// shadow's failure code), "published" or "kept_app_night".
func (c *client) scoreJob(ctx context.Context, conf Config, st *state, s *Summary, j *ScoreJob) (string, error) {
	src, e := c.scoreSources(ctx, j)
	if e != nil {
		return "", e
	}
	rules, e := c.scoreRules(ctx, conf, st, s)
	if e != nil {
		return "", e
	}
	prep, e := c.scorePrep(ctx, j, src)
	if e != nil {
		return "", e
	}
	work, e := os.MkdirTemp(st.dir, "work-")
	if e != nil {
		return "", ErrLocal
	}
	defer removeWork(work)
	refresh := func() (originals, error) {
		fresh, e := c.scoreSources(ctx, j)
		if e != nil {
			return originals{}, e
		}
		if fresh.SourceSnapshot != src.SourceSnapshot {
			return originals{}, ErrChanged
		}
		return originals{Sources: fresh.Sources}, nil
	}
	// One source is its own night; two or more compose exactly as a merge.
	b, e := c.buildNight(ctx, conf, *rules, work, j.NightID, originals{Sources: src.Sources}, refresh, 1, s, nil)
	if e != nil {
		return "", e
	}
	if b.mismatch {
		return "", ErrMismatch
	}
	if b.best.NightID != j.NightID {
		return "", errScoreIdentity
	}
	pack, night, e := pipelineBuild(ctx, conf, *rules, work, b.output, b.best, prep)
	if e != nil {
		return "", e
	}
	if conf.ScoreMode == ScoreShadow {
		return "shadow", c.shadowJob(ctx, st, j, src, prep != nil, pack, night)
	}
	return c.publishJob(ctx, work, j, src, s.ScoreConfig, pack, night)
}

// scoreSources is score/source for the lease, checked: the same job and
// attempt, 1..10 sources, each with its partCount log parts (site main issues
// every raw object; the prep branch slices to partCount).
func (c *client) scoreSources(ctx context.Context, j *ScoreJob) (scoreSource, error) {
	var src scoreSource
	if e := c.scoreCall(ctx, j, "source", map[string]any{"jobId": j.JobID, "attempt": j.Attempt}, &src, maxControlReplyBytes); e != nil {
		return src, e
	}
	if src.Job.JobID != j.JobID || src.Job.Attempt != j.Attempt || src.Job.NightID != j.NightID || !validHash(src.SourceSnapshot) {
		return src, ErrProtocol
	}
	if len(src.Sources) == 0 {
		return src, errNoSources
	}
	if len(src.Sources) > 10 {
		return src, ErrSourceLimit
	}
	for i := range src.Sources {
		m := &src.Sources[i]
		if m.Manifest.PartCount < 1 || len(m.Parts) < m.Manifest.PartCount {
			return src, ErrProtocol
		}
		m.Parts = m.Parts[:m.Manifest.PartCount]
	}
	return src, nil
}

// scorePrep is the job's reference raw's prep excerpt, or nil when that
// upload carried none. Its bytes must match the manifest's descriptor.
func (c *client) scorePrep(ctx context.Context, j *ScoreJob, src scoreSource) ([]byte, error) {
	for _, s := range src.Sources {
		if s.Manifest.RawHash != j.RawHash || s.Prep == nil {
			continue
		}
		want := s.Manifest.Prep
		if want == nil || s.Prep.Object != want.Object || want.Bytes < 1 || want.Bytes > prepMaxBytes || want.RawBytes < 1 || want.RawBytes > prepMaxBytes {
			return nil, ErrIntegrity
		}
		body, e := c.download(ctx, *s.Prep)
		if e != nil {
			return nil, e
		}
		gz, e := io.ReadAll(io.LimitReader(body, want.Bytes+1))
		body.Close()
		if e != nil {
			return nil, ErrTransfer
		}
		if int64(len(gz)) != want.Bytes || digest(gz) != want.SHA256 {
			return nil, ErrIntegrity
		}
		z, e := gzip.NewReader(bytes.NewReader(gz))
		if e != nil {
			return nil, ErrIntegrity
		}
		prep, e := io.ReadAll(io.LimitReader(z, want.RawBytes+1))
		z.Close()
		if e != nil || int64(len(prep)) != want.RawBytes {
			return nil, ErrIntegrity
		}
		return prep, nil
	}
	return nil, nil
}

// shadowJob keeps the night, its pack and the field diff against the stored
// night under <state>/shadow/<nightId>/ and settles the job. It never calls a
// publishing route.
func (c *client) shadowJob(ctx context.Context, st *state, j *ScoreJob, src scoreSource, withPrep bool, pack Pack, night []byte) error {
	dir := filepath.Join(st.dir, "shadow", j.NightID)
	if os.RemoveAll(dir) != nil || os.MkdirAll(filepath.Join(dir, "pack"), 0700) != nil {
		return ErrLocal
	}
	manifest, e := json.Marshal(pack.Manifest)
	if e != nil || os.WriteFile(filepath.Join(dir, "night.json.gz"), gzipBytes(night), 0600) != nil || os.WriteFile(filepath.Join(dir, "pack", "manifest.json"), manifest, 0600) != nil {
		return ErrLocal
	}
	for _, f := range pack.Files {
		b, e := os.ReadFile(f)
		if e != nil || os.WriteFile(filepath.Join(dir, "pack", filepath.Base(f)), b, 0600) != nil {
			return ErrLocal
		}
	}
	report := shadowDiff{JobID: j.JobID, Attempt: j.Attempt, NightID: j.NightID, Engine: Version, Sources: len(src.Sources), Prep: withPrep, BuiltContentHash: pack.Manifest.Revision, Paths: []diffPath{}}
	var stored struct {
		Night *struct {
			ContentHash string          `json:"contentHash"`
			ScoredBy    string          `json:"scoredBy"`
			File        json.RawMessage `json:"file"`
		} `json:"night"`
	}
	cause := c.scoreCall(ctx, j, "night", map[string]any{"jobId": j.JobID, "attempt": j.Attempt}, &stored, scoreNightMaxBytes)
	switch {
	case cause == errNotFound:
		report.Stored, cause = "unavailable", errStoredUnavailable // no S-C.1 route
	case cause == errNightTooLarge:
		report.Stored = "too_large"
	case cause != nil:
		return cause
	case stored.Night == nil:
		report.Stored, cause = "none", errNoPublishedNight
	default:
		report.Stored, report.StoredScoredBy = "present", stored.Night.ScoredBy
		if !validHash(stored.Night.ContentHash) || (report.StoredScoredBy != "app" && report.StoredScoredBy != "server") {
			return ErrProtocol
		}
		report.StoredContentHash = stored.Night.ContentHash
		if e := report.compare(night, stored.Night.File); e != nil {
			return e
		}
	}
	b, e := json.MarshalIndent(report, "", "  ")
	if e != nil || os.WriteFile(filepath.Join(dir, "diff.json"), append(b, '\n'), 0600) != nil {
		return ErrLocal
	}
	if cause != nil {
		return cause
	}
	return c.settle(ctx, j, "done", "")
}

// shadowDiff is diff.json: counts and field paths only. No value and no name
// is written (fieldShape; a player's key is always *).
type shadowDiff struct {
	JobID             string     `json:"jobId"`
	Attempt           int        `json:"attempt"`
	NightID           string     `json:"nightId"`
	Engine            string     `json:"engine"`
	Sources           int        `json:"sources"`
	Prep              bool       `json:"prep"`
	Stored            string     `json:"stored"`
	StoredScoredBy    string     `json:"storedScoredBy,omitempty"`
	BuiltContentHash  string     `json:"builtContentHash"`
	StoredContentHash string     `json:"storedContentHash,omitempty"`
	Equal             bool       `json:"equal"`
	Differences       int        `json:"differences"`
	Paths             []diffPath `json:"paths"`
}

type diffPath struct {
	Path  string `json:"path"`
	Kind  string `json:"kind"` // changed, added (built only), removed (stored only)
	Count int    `json:"count"`
}

type diffLeaf struct{ path, value string }

func (d *shadowDiff) compare(built, stored []byte) error {
	var a, b any
	if json.Unmarshal(built, &a) != nil || json.Unmarshal(stored, &b) != nil {
		return ErrProtocol
	}
	names := map[string]bool{}
	for _, doc := range []any{a, b} {
		m, _ := doc.(map[string]any)
		if p, ok := m["players"].(map[string]any); ok {
			for k := range p {
				names[k] = true
			}
		}
		if l, ok := m["loggers"].([]any); ok {
			for _, v := range l {
				if s, ok := v.(string); ok {
					names[s] = true
				}
			}
		}
	}
	x, y := map[string]diffLeaf{}, map[string]diffLeaf{}
	flatten(a, nil, nil, names, x)
	flatten(b, nil, nil, names, y)
	counts := map[[2]string]int{}
	for k, l := range x {
		if o, ok := y[k]; !ok {
			counts[[2]string{l.path, "added"}]++
		} else if o.value != l.value {
			counts[[2]string{l.path, "changed"}]++
		}
	}
	for k, l := range y {
		if _, ok := x[k]; !ok {
			counts[[2]string{l.path, "removed"}]++
		}
	}
	for k, n := range counts {
		d.Paths = append(d.Paths, diffPath{k[0], k[1], n})
		d.Differences += n
	}
	sort.Slice(d.Paths, func(i, j int) bool {
		if d.Paths[i].Path != d.Paths[j].Path {
			return d.Paths[i].Path < d.Paths[j].Path
		}
		return d.Paths[i].Kind < d.Paths[j].Kind
	})
	d.Equal = d.Differences == 0
	return nil
}

// flatten maps every leaf to its exact key (for matching) and its written
// path (for the report): object keys pass only as field names (never a
// player's key), array indices as [].
func flatten(v any, key, path []string, names map[string]bool, out map[string]diffLeaf) {
	join := func() string { return strings.Join(path, ".") }
	switch t := v.(type) {
	case map[string]any:
		if len(t) == 0 {
			out[strings.Join(key, "\x00")] = diffLeaf{join(), "{}"}
		}
		for k, child := range t {
			part := k
			if names[k] || !fieldShape.MatchString(k) || (len(path) == 1 && path[0] == "players") {
				part = "*"
			}
			flatten(child, append(append([]string{}, key...), k), append(append([]string{}, path...), part), names, out)
		}
	case []any:
		if len(t) == 0 {
			out[strings.Join(key, "\x00")] = diffLeaf{join(), "[]"}
		}
		for i, child := range t {
			p := append([]string{}, path...)
			if len(p) > 0 {
				p[len(p)-1] += "[]"
			} else {
				p = []string{"[]"}
			}
			flatten(child, append(append([]string{}, key...), strconv.Itoa(i)), p, names, out)
		}
	default:
		b, _ := json.Marshal(t)
		out[strings.Join(key, "\x00")] = diffLeaf{join(), string(b)}
	}
}

// provenance is score_publish's scored block from the run's score_config
// note: hosted rules revision and baseline version, or null (built-in).
func provenance(note *ScoreConfig) map[string]any {
	out := map[string]any{"engine": Version, "rulesRevision": nil, "baselineVersion": nil}
	if note == nil {
		return out
	}
	if r, ok := strings.CutPrefix(note.Rules, "hosted:"); ok && rulesRevisionShape.MatchString(r) {
		if n, e := strconv.ParseInt(r, 10, 64); e == nil {
			out["rulesRevision"] = n
		}
	}
	if b, ok := strings.CutPrefix(note.Baseline, "hosted:"); ok && baselineVersionShape.MatchString(b) {
		out["baselineVersion"] = b
	}
	return out
}

type scorePublished struct {
	JobID       string       `json:"jobId"`
	Attempt     int          `json:"attempt"`
	AttemptKey  string       `json:"attemptKey"`
	NightUpload *DraftUpload `json:"nightUpload"`
	PackUploads []Upload     `json:"packUploads"`
}

// publishJob is S-C's score_publish, the uploads, then score_finish. Nothing
// is published before finish, and finish settles the job.
func (c *client) publishJob(ctx context.Context, work string, j *ScoreJob, src scoreSource, note *ScoreConfig, pack Pack, night []byte) (string, error) {
	draft := filepath.Join(work, "score-night.json.gz")
	gz := gzipBytes(night)
	if os.WriteFile(draft, gz, 0600) != nil {
		return "", ErrLocal
	}
	body := map[string]any{
		"jobId": j.JobID, "attempt": j.Attempt, "sourceSnapshot": src.SourceSnapshot,
		"night":  map[string]any{"sha256": digest(gz), "bytes": len(gz), "rawBytes": len(night)},
		"pack":   pack.Manifest,
		"scored": provenance(note),
	}
	var r scorePublished
	if e := c.scoreCall(ctx, j, "publish", body, &r, maxControlReplyBytes); e != nil {
		return "", e
	}
	objects := []Object{pack.Manifest.Browse}
	for _, f := range pack.Manifest.Fights {
		objects = append(objects, f.Object)
	}
	if r.JobID != j.JobID || r.Attempt != j.Attempt || r.NightUpload == nil || len(r.PackUploads) != len(objects) || len(pack.Files) != len(objects) {
		return "", ErrProtocol
	}
	type slot struct{ state, url, file string }
	slots := []slot{{r.NightUpload.State, r.NightUpload.SignedURL, draft}}
	for i, d := range r.PackUploads {
		if d.Part != i || d.Object != objects[i] || d.Path == "" {
			return "", ErrProtocol
		}
		slots = append(slots, slot{d.State, d.SignedURL, pack.Files[i]})
	}
	for _, u := range slots {
		switch {
		case u.state == "uploaded" && u.url == "":
		case u.state == "missing":
			if time.Until(j.deadline) < scoreLeaseMargin {
				return "", errLeaseLost
			}
			if e := c.put(ctx, u.url, u.file); e != nil {
				return "", e
			}
		default:
			return "", ErrProtocol
		}
	}
	var done struct {
		JobID       string `json:"jobId"`
		Status      string `json:"status"`
		Outcome     string `json:"outcome"`
		NightID     string `json:"nightId"`
		ContentHash string `json:"contentHash"`
	}
	if e := c.scoreCall(ctx, j, "finish", map[string]any{"jobId": j.JobID, "attempt": j.Attempt}, &done, maxControlReplyBytes); e != nil {
		return "", e
	}
	if done.JobID != j.JobID || done.Status != "done" || done.NightID != j.NightID || (done.Outcome != "published" && done.Outcome != "kept_app_night") {
		return "", ErrProtocol
	}
	return done.Outcome, nil
}

// scoreCall is a score route call inside the lease: refused locally once the
// lease has less than scoreLeaseMargin left.
func (c *client) scoreCall(ctx context.Context, j *ScoreJob, route string, body, out any, limit int64) error {
	if time.Until(j.deadline) < scoreLeaseMargin {
		return errLeaseLost
	}
	return c.scoreRequest(ctx, route, body, out, limit)
}

// scoreRequest posts to score/<route> and maps the site's {"error":code}
// refusals (score-publish/CONTRACT.md). Only 403 publish_disabled is not an
// auth failure.
func (c *client) scoreRequest(ctx context.Context, route string, body, out any, limit int64) error {
	b, e := json.Marshal(body)
	if e != nil || len(b) > 256<<10 {
		return ErrProtocol
	}
	rctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	r, e := http.NewRequestWithContext(rctx, "POST", c.base+workerBase+"score/"+route, bytes.NewReader(b))
	if e != nil {
		return ErrProtocol
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	r.Header.Set("Content-Type", "application/json")
	resp, e := c.http.Do(r)
	if e != nil {
		if ctx.Err() != nil {
			return ErrBudget
		}
		return ErrTransfer
	}
	defer resp.Body.Close()
	reply, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if e != nil {
		return ErrTransfer
	}
	if int64(len(reply)) > limit {
		return ErrProtocol
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if out != nil && json.Unmarshal(reply, out) != nil {
			return ErrProtocol
		}
		return nil
	}
	var v struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(reply, &v)
	switch resp.StatusCode {
	case 401:
		return ErrAuth
	case 403:
		if v.Error == "publish_disabled" {
			return errPublishDisabled
		}
		return ErrAuth
	case 404:
		return errNotFound
	case 409:
		switch v.Error {
		case "lease_lost", "stale_attempt":
			return errLeaseLost
		case "sources_changed":
			return ErrChanged
		case "upload_conflict":
			return errUploadConflict
		case "parts_pending":
			return errPartsPending
		case "night_identity":
			return errScoreIdentity
		case "superseded":
			return errSuperseded
		case "no_sources":
			return errNoSources
		case "sources_unverified", "not_ready":
			return ErrRetry
		}
	case 413:
		if v.Error == "night_too_large" {
			return errNightTooLarge
		}
	case 422:
		if v.Error == "night_invalid" {
			return errNightInvalid
		}
	}
	if resp.StatusCode >= 500 || resp.StatusCode == 429 || v.Error == "try_again" {
		return ErrRetry
	}
	return ErrProtocol
}
