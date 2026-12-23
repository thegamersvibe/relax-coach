package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// The site's worker action score_config: the officers' saved raid rules and
// the hosted baseline, the same rows /api/companion/raid-rules and
// /api/companion/baseline serve (contract in docs/raid/WORKER.md). The worker
// reads it once per run and scores every night of the run with one config.
const scoreConfigPath = "score/config"

// The bodies the site sent last, kept in <RAID_WORKER_STATE_DIR>/score-config/
// so the same revision/version is never downloaded twice.
const scoreConfigDir = "score-config"

const (
	rulesCacheName    = "rules.json"
	baselineCacheName = "baseline.json"
	foreverFileName   = "baseline-forever.json"
)

// Every body byte may be escaped as \u00XX (6 bytes) in the JSON reply.
var scoreConfigReplyMax = int64(6*(cfg.HostedRulesMaxBytes()+upload.BaselineMaxBytes) + 16<<10)

var (
	baselineVersionShape = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\.[1-9][0-9]*$`)
	sha256Shape          = regexp.MustCompile(`^[0-9a-f]{64}$`)
	rulesRevisionShape   = regexp.MustCompile(`^[1-9][0-9]{0,15}$`)
)

// errNoScoreConfig: the site has no score_config route (404/405, an older
// deploy). The worker then scores exactly as before it existed.
var errNoScoreConfig = errors.New("score_config_unavailable")

// ScoreConfig says which rules and baseline scored this run's nights. It is
// part of the run summary (the run's one log line).
//
//	Rules:    "hosted:<revision>" (the officers' saved rules) or "built_in"
//	Baseline: "hosted:<version>" (the site's snapshot), "role" (a refused
//	          snapshot: role baselines only) or "rules_dir" (whatever
//	          RAID_WORKER_RULES_DIR holds, the pre-score_config behaviour)
//	Notes:    fixed codes, only when something fell back
type ScoreConfig struct {
	Rules    string   `json:"rules"`
	Baseline string   `json:"baseline"`
	Notes    []string `json:"notes,omitempty"`
}

// configDoc is one score_config document: rules carry Revision, the baseline
// Version. Body is nil only for an "unchanged" reply.
type configDoc struct {
	Revision int64
	Version  string
	SHA256   string
	Body     []byte
}

func (d *configDoc) id(rules bool) string {
	if rules {
		return strconv.FormatInt(d.Revision, 10)
	}
	return d.Version
}

// scoreRules returns the config for one night: the run's single score_config
// read (made on first use), as a detached snapshot.
func (c *client) scoreRules(ctx context.Context, conf Config, st *state, s *Summary) (*cfg.Config, error) {
	if !c.configRead {
		c.configRead = true
		var note ScoreConfig
		c.config, note, c.configID, c.configErr = c.readScoreConfig(ctx, conf, st)
		if c.configErr == nil {
			s.ScoreConfig = &note
		}
	}
	if c.configErr != nil {
		return nil, c.configErr
	}
	out := c.config.Snapshot()
	return &out, nil
}

// readScoreConfig also returns the config identity of the documents applied
// (configIdentity): taken from the fetched or reused documents themselves,
// never read back from the cache, so a cache that cannot be written changes
// neither the night nor the identity its publication records.
func (c *client) readScoreConfig(ctx context.Context, conf Config, st *state) (*cfg.Config, ScoreConfig, string, error) {
	dir := filepath.Join(st.dir, scoreConfigDir)
	cachedRules := readConfigCache(dir, rulesCacheName, true)
	cachedBaseline := readConfigCache(dir, baselineCacheName, false)
	rules, baseline, e := c.fetchScoreConfig(ctx, cachedRules, cachedBaseline)
	if e == errNoScoreConfig {
		// The rules dir as it is, its own baseline-forever.json included, is
		// loaded only when the site sends no config (here) or no baseline
		// (applyScoreConfig); a hosted baseline replaces that file unread.
		builtIn, e := cfg.Load(conf.RulesDir)
		if e != nil {
			return nil, ScoreConfig{}, "", ErrConfig
		}
		note := ScoreConfig{Rules: "built_in", Baseline: "rules_dir", Notes: []string{errNoScoreConfig.Error()}}
		return builtIn, note, appliedIdentity(note, nil, nil, builtIn.ErasSHA256()), nil
	}
	if e != nil {
		return nil, ScoreConfig{}, "", e
	}
	// The cache only saves a later download: a document that cannot be kept
	// still scores this run, and the summary says so. A later run names
	// whatever the cache holds, and the site answers unchanged only for that.
	var cacheNotes []string
	if storeConfigCache(dir, rulesCacheName, rules, true) != nil {
		cacheNotes = append(cacheNotes, "cache_write_failed:rules")
	}
	if storeConfigCache(dir, baselineCacheName, baseline, false) != nil {
		cacheNotes = append(cacheNotes, "cache_write_failed:baseline")
	}
	scored, note, e := applyScoreConfig(os.DirFS(filepath.Clean(conf.RulesDir)), rules, baseline)
	if e != nil {
		return nil, ScoreConfig{}, "", e
	}
	id := appliedIdentity(note, rules, baseline, scored.ErasSHA256())
	note.Notes = append(note.Notes, cacheNotes...)
	return scored, note, id, nil
}

// appliedIdentity is configIdentity from the applied note and the documents
// this run holds in memory: a hosted document adds the sha256 the site named,
// which decodeConfigDoc and readConfigCache checked against its body bytes.
// eras is the sha256 of the rules dir's table of dated snapshots, "" without one.
func appliedIdentity(note ScoreConfig, rules, baseline *configDoc, eras string) string {
	r := "rules=" + note.Rules
	if strings.HasPrefix(note.Rules, "hosted:") && rules != nil {
		r += "@" + rules.SHA256
	}
	b := "baseline=" + note.Baseline
	if strings.HasPrefix(note.Baseline, "hosted:") && baseline != nil {
		b += "@" + baseline.SHA256
	}
	if eras != "" {
		b += ";eras=" + eras
	}
	return r + ";" + b
}

// applyScoreConfig lays the site's documents over the built-in files with the
// app's own loaders: the snapshot as baseline-forever.json (cfg.LoadFS, as the
// app loads its hosted baseline cache; a table of dated snapshots in the rules
// dir goes before it), then the rules document from bytes
// (cfg.LoadHostedFS, the app's hosted overlay). A document the loader refuses,
// or one whose own revision/version is not the one the site named, is not
// used: built-in rules, role baselines. Never a failure.
func applyScoreConfig(root fs.FS, rules, baseline *configDoc) (*cfg.Config, ScoreConfig, error) {
	note := ScoreConfig{Rules: "built_in", Baseline: "rules_dir"}
	if baseline == nil {
		note.Notes = append(note.Notes, "no_site_baseline")
	} else {
		without := replaceFile{root, foreverFileName, nil}
		c, e := cfg.LoadFS(without)
		if e != nil {
			return nil, ScoreConfig{}, ErrConfig
		}
		// Checked by itself: with dated snapshots in the rules dir the config
		// does not read this document, and the note still names it.
		if b, e := c.CheckForever(baseline.Body); e == nil && b.Version == baseline.Version {
			root, note.Baseline = replaceFile{root, foreverFileName, baseline.Body}, "hosted:"+baseline.Version
		} else {
			root, note.Baseline = without, "role"
			note.Notes = append(note.Notes, "baseline_refused:"+baseline.Version)
		}
	}
	if rules == nil {
		note.Notes = append(note.Notes, "no_site_rules")
	} else {
		c, e := cfg.LoadHostedFS(root, rules.Body)
		if e == nil && c.RulesSource().Hosted && c.RulesSource().Revision == rules.Revision {
			note.Rules = "hosted:" + strconv.FormatInt(rules.Revision, 10)
			// Officer avoidable entries this bundle cannot apply are dropped,
			// never the document; the number of entries not applied is
			// recorded (a section dropped whole: each entry it carried).
			if n := c.HostedAvoidableDroppedEntries(); n > 0 {
				note.Notes = append(note.Notes, "avoidable_dropped:"+strconv.Itoa(n))
			}
			// Officer healer-section refusals (scoring 1.10.5 section 5).
			if n := len(c.HostedHealerDropped()); n > 0 {
				note.Notes = append(note.Notes, "healer_dropped:"+strconv.Itoa(n))
			}
			if n := len(c.HostedNightDropped()); n > 0 {
				note.Notes = append(note.Notes, "night_dropped:"+strconv.Itoa(n))
			}
			return c, note, nil
		}
		if e != nil && !errors.Is(e, cfg.ErrHostedRulesRefused) {
			return nil, ScoreConfig{}, ErrConfig
		}
		note.Notes = append(note.Notes, "rules_refused:"+strconv.FormatInt(rules.Revision, 10))
	}
	c, e := cfg.LoadFS(root)
	if e != nil {
		return nil, ScoreConfig{}, ErrConfig
	}
	return c, note, nil
}

// replaceFile serves body as name over files (nil body: name does not exist).
type replaceFile struct {
	fs.FS
	name string
	body []byte
}

func (f replaceFile) ReadFile(name string) ([]byte, error) {
	if name != f.name {
		return fs.ReadFile(f.FS, name)
	}
	if f.body == nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return slices.Clone(f.body), nil
}

func (f replaceFile) Open(name string) (fs.File, error) {
	if name != f.name {
		return f.FS.Open(name)
	}
	if f.body == nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return &memFile{name: name, Reader: bytes.NewReader(f.body), size: int64(len(f.body))}, nil
}

type memFile struct {
	*bytes.Reader
	name string
	size int64
}

func (f *memFile) Stat() (fs.FileInfo, error) { return memInfo{f.name, f.size}, nil }
func (f *memFile) Close() error               { return nil }

type memInfo struct {
	name string
	size int64
}

func (i memInfo) Name() string       { return i.name }
func (i memInfo) Size() int64        { return i.size }
func (i memInfo) Mode() fs.FileMode  { return 0444 }
func (i memInfo) ModTime() time.Time { return time.Time{} }
func (i memInfo) IsDir() bool        { return false }
func (i memInfo) Sys() any           { return nil }

// fetchScoreConfig makes the run's one score_config call, naming the cached
// documents in have. It returns the current documents (nil: none saved), an
// "unchanged" one replaced by its cached copy.
func (c *client) fetchScoreConfig(ctx context.Context, rules, baseline *configDoc) (*configDoc, *configDoc, error) {
	have := map[string]any{}
	if rules != nil {
		have["rules"] = map[string]any{"revision": rules.Revision, "sha256": rules.SHA256}
	}
	if baseline != nil {
		have["baseline"] = map[string]any{"version": baseline.Version, "sha256": baseline.SHA256}
	}
	body := map[string]any{}
	if len(have) > 0 {
		body["have"] = have
	}
	b, e := json.Marshal(body)
	if e != nil {
		return nil, nil, ErrProtocol
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	r, e := http.NewRequestWithContext(ctx, "POST", c.base+workerBase+scoreConfigPath, bytes.NewReader(b))
	if e != nil {
		return nil, nil, ErrProtocol
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	r.Header.Set("Content-Type", "application/json")
	// As the app: this worker applies the officers' avoidable section.
	r.Header.Set(upload.RaidRulesReaderHeader, upload.RaidRulesReader)
	resp, e := c.http.Do(r)
	if e != nil {
		return nil, nil, ErrTransfer
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return nil, nil, ErrAuth
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		return nil, nil, errNoScoreConfig
	case resp.StatusCode >= 500 || resp.StatusCode == 429:
		return nil, nil, ErrRetry
	case resp.StatusCode != 200:
		return nil, nil, ErrProtocol
	}
	reply, e := io.ReadAll(io.LimitReader(resp.Body, scoreConfigReplyMax+1))
	if e != nil {
		return nil, nil, ErrTransfer
	}
	if int64(len(reply)) > scoreConfigReplyMax {
		return nil, nil, ErrProtocol
	}
	return decodeScoreConfig(reply, rules, baseline)
}

// decodeScoreConfig reads a 200 reply: exactly {rules, baseline}, each
// checked by decodeConfigDoc against the cached copy named in have.
func decodeScoreConfig(reply []byte, rules, baseline *configDoc) (*configDoc, *configDoc, error) {
	var top map[string]json.RawMessage
	if strictObject(reply, &top) != nil || len(top) != 2 || top["rules"] == nil || top["baseline"] == nil {
		return nil, nil, ErrProtocol
	}
	gotRules, e := decodeConfigDoc(top["rules"], true, rules)
	if e != nil {
		return nil, nil, e
	}
	gotBaseline, e := decodeConfigDoc(top["baseline"], false, baseline)
	if e != nil {
		return nil, nil, e
	}
	return gotRules, gotBaseline, nil
}

// strictObject decodes one JSON object with unique keys and nothing after it.
func strictObject(raw []byte, out *map[string]json.RawMessage) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return ErrProtocol
	}
	m := map[string]json.RawMessage{}
	for d.More() {
		t, e = d.Token()
		key, ok := t.(string)
		if e != nil || !ok {
			return ErrProtocol
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return ErrProtocol
		}
		if _, dup := m[key]; dup {
			return ErrProtocol
		}
		m[key] = v
	}
	if t, e = d.Token(); e != nil || t != json.Delim('}') {
		return ErrProtocol
	}
	if _, e = d.Token(); e != io.EOF {
		return ErrProtocol
	}
	*out = m
	return nil
}

// decodeConfigDoc checks one document of the reply: null, the full document
// (its body's sha256 recomputed), or "unchanged" for exactly the cached one.
func decodeConfigDoc(raw json.RawMessage, rules bool, cached *configDoc) (*configDoc, error) {
	if string(raw) == "null" {
		return nil, nil
	}
	var m map[string]json.RawMessage
	if strictObject(raw, &m) != nil || len(m) != 3 {
		return nil, ErrProtocol
	}
	d := &configDoc{}
	idKey := "version"
	if rules {
		idKey = "revision"
	}
	if m[idKey] == nil || json.Unmarshal(m["sha256"], &d.SHA256) != nil || !sha256Shape.MatchString(d.SHA256) {
		return nil, ErrProtocol
	}
	if rules {
		if !rulesRevisionShape.Match(m[idKey]) {
			return nil, ErrProtocol
		}
		d.Revision, _ = strconv.ParseInt(string(m[idKey]), 10, 64)
		if d.Revision > 1<<53-1 {
			return nil, ErrProtocol
		}
	} else if json.Unmarshal(m[idKey], &d.Version) != nil || !baselineVersionShape.MatchString(d.Version) {
		return nil, ErrProtocol
	}
	if string(m["unchanged"]) == "true" {
		if cached == nil || cached.Revision != d.Revision || cached.Version != d.Version || cached.SHA256 != d.SHA256 {
			return nil, ErrProtocol
		}
		return cached, nil
	}
	// The body must be a JSON string: encoding/json leaves body untouched on
	// null, which would read as the empty document. null is valid only for a
	// whole document (nothing saved), never for its body.
	var body string
	if len(m["body"]) == 0 || m["body"][0] != '"' || json.Unmarshal(m["body"], &body) != nil {
		return nil, ErrProtocol
	}
	limit := upload.BaselineMaxBytes
	if rules {
		limit = cfg.HostedRulesMaxBytes()
	}
	if len(body) > limit || digest([]byte(body)) != d.SHA256 {
		return nil, ErrProtocol
	}
	d.Body = []byte(body)
	return d, nil
}

// cacheDirUsable reports whether dir may hold the cache: absent, or a real
// directory (os.Lstat: a symlink there is refused, never followed).
func cacheDirUsable(dir string) bool {
	info, e := os.Lstat(dir)
	if errors.Is(e, fs.ErrNotExist) {
		return true
	}
	return e == nil && info.IsDir()
}

// readConfigCache returns the cached document, or nil when there is none, it
// is not intact, or the cache dir is refused (then the site sends it again).
func readConfigCache(dir, name string, rules bool) *configDoc {
	if !cacheDirUsable(dir) {
		return nil
	}
	b, e := readRegular(filepath.Join(dir, name), scoreConfigReplyMax)
	if e != nil {
		return nil
	}
	d, e := decodeConfigDoc(b, rules, nil)
	if e != nil || d == nil {
		return nil
	}
	return d
}

// storeConfigCache keeps the site's current document (removes it for null),
// by rename of a complete, synced temp file. A refused cache dir (a symlink)
// is neither written nor removed through.
func storeConfigCache(dir, name string, d *configDoc, rules bool) error {
	if !cacheDirUsable(dir) {
		return ErrLocal
	}
	path := filepath.Join(dir, name)
	if d == nil {
		if e := os.Remove(path); e != nil && !errors.Is(e, fs.ErrNotExist) {
			return ErrLocal
		}
		return nil
	}
	v := map[string]any{"sha256": d.SHA256, "body": string(d.Body)}
	if rules {
		v["revision"] = d.Revision
	} else {
		v["version"] = d.Version
	}
	b, e := json.Marshal(v)
	if e != nil {
		return ErrLocal
	}
	if old, e := readRegular(path, scoreConfigReplyMax); e == nil && bytes.Equal(old, b) {
		return nil
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return ErrLocal
	}
	f, e := os.CreateTemp(dir, ".cache-")
	if e != nil {
		return ErrLocal
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e != nil || ce != nil {
		return ErrLocal
	}
	if os.Rename(tmp, path) != nil {
		return ErrLocal
	}
	if dh, e := os.Open(dir); e == nil {
		_ = dh.Sync()
		dh.Close()
	}
	return nil
}
