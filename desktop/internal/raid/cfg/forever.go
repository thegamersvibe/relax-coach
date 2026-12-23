package cfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ForeverPolicy is optional for older rule sets; without it no external file
// may be applied. Encounter exclusions are data, not compiled encounter IDs.
type ForeverPolicy struct {
	MinEntries         int     `json:"min_entries"`
	ExcludedEncounters []int64 `json:"excluded_encounters"`
}

// ErrForeverBaseline identifies a refused optional snapshot; only absence is benign.
var ErrForeverBaseline = errors.New("baseline-forever.json")

// ErrForeverSnapshotThreshold refuses a snapshot that tries to set the entry
// threshold: scoring.json forever_baseline.min_entries alone owns it.
var ErrForeverSnapshotThreshold = errors.New("min_entries: refused in the snapshot; scoring.json forever_baseline.min_entries owns the threshold")

// ForeverBaseline is a private, dated Statistics snapshot, never an embedded rule.
// Early manual exports carry their date in source.fetchedUtc and omit build.
// An omitted build remains unknown; it is not inferred from the combat log.
type ForeverBaseline struct {
	Schema  int           `json:"schema"`
	Version string        `json:"version"`
	Source  ForeverSource `json:"source"`
	Date    string        `json:"date,omitempty"`
	Build   string        `json:"build,omitempty"`
	Bosses  []ForeverBoss `json:"bosses"`
	Cells   []ForeverCell `json:"cells"`
}
type ForeverSource struct {
	Name       string         `json:"name"`
	URL        string         `json:"url"`
	FetchedUTC string         `json:"fetchedUtc"`
	How        string         `json:"how"`
	Filters    ForeverFilters `json:"filters"`
	Terms      string         `json:"terms"`
	Unknown    []string       `json:"unknown"`
}
type ForeverFilters struct {
	Phase      int    `json:"phase"`
	PhaseName  string `json:"phaseName"`
	Location   string `json:"location"`
	Difficulty string `json:"difficulty"`
	Bracket    string `json:"bracket"`
	DamageMode string `json:"damageMode"`
}
type ForeverBoss struct {
	BossID      int64  `json:"bossId"`
	Name        string `json:"name"`
	Kills       int64  `json:"kills"`
	EncounterID *int64 `json:"encounterId"`
	// Source names where this boss's cells come from: ForeverSourceForeverLogs
	// (also when the key is absent, as in every file written before it) or
	// ForeverSourceWarcraftLogs. Any other value, or an empty one, is refused.
	Source string `json:"source,omitempty"`
}

// The two providers a snapshot boss may name. The file-level source stays the
// Forever Logs attribution; a merged file marks its other bosses per boss.
const (
	ForeverSourceForeverLogs  = "foreverlogs"
	ForeverSourceWarcraftLogs = "warcraftlogs"
)

type ForeverCell struct {
	BossID  int64   `json:"bossId"`
	Metric  string  `json:"metric"`
	Class   string  `json:"class"`
	Spec    string  `json:"spec"`
	Profile *string `json:"profile"`
	Median  float64 `json:"median"`
	P75     float64 `json:"p75"`
	Entries int64   `json:"entries"`
	// P90 and Pooled belong to the share metrics only (ShareMetric): the top
	// tenth's share, and whether the numbers are the spec's over all bosses.
	P90    *float64 `json:"p90,omitempty"`
	Pooled *bool    `json:"pooled,omitempty"`
}

// The share metrics (scoring 1.11.0): the part of a kill a player of the spec
// was active, over the whole pull, or for a healer over the time someone
// needed healing. Values are shares of 1. Warcraft Logs files only.
const (
	MetricActivity     = "activity"
	MetricActivityNeed = "activity_need"
)

// ShareMetric reports a metric whose cells hold shares, not rates.
func ShareMetric(metric string) bool { return metric == MetricActivity || metric == MetricActivityNeed }

func (v ForeverCell) clone() ForeverCell {
	v.Profile, v.P90, v.Pooled = copyPointer(v.Profile), copyPointer(v.P90), copyPointer(v.Pooled)
	return v
}

// checkShare is the extra shape of a share cell, and the refusal of its two
// fields on any other metric. The caller has checked median and p75.
func (v ForeverCell) checkShare(wcl bool) error {
	if !ShareMetric(v.Metric) {
		if v.P90 != nil {
			return fmt.Errorf(".p90: only for activity metrics")
		}
		if v.Pooled != nil {
			return fmt.Errorf(".pooled: only for activity metrics")
		}
		return nil
	}
	if !wcl {
		return fmt.Errorf(".metric: %s needs a Warcraft Logs file", v.Metric)
	}
	if v.Median <= 0 {
		return fmt.Errorf(".median: a share must be above 0")
	}
	if v.P90 == nil || *v.P90 < v.P75 || *v.P90 > 1 {
		return fmt.Errorf(".p90: required, at least p75 and at most 1")
	}
	return nil
}

func (b *ForeverBaseline) clone() *ForeverBaseline {
	if b == nil {
		return nil
	}
	out := *b
	out.Source.Unknown = slices.Clone(b.Source.Unknown)
	out.Bosses = slices.Clone(b.Bosses)
	for i := range out.Bosses {
		out.Bosses[i].EncounterID = copyPointer(out.Bosses[i].EncounterID)
	}
	out.Cells = slices.Clone(b.Cells)
	for i := range out.Cells {
		out.Cells[i] = out.Cells[i].clone()
	}
	return &out
}
func (c *Config) loadForever(files fs.FS) error {
	raw, err := fs.ReadFile(files, "baseline-forever.json")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrForeverBaseline, err)
	}
	b, err := decodeForever(raw, c)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrForeverBaseline, err)
	}
	c.Forever = b
	return nil
}

// formerForeverProfiles are the five profile ids removed with spec ids 1.1.0
// (gearing styles, not talent trees), with the class each belonged to. A
// baseline written before that may still map cells to them: such a cell loads
// as unmapped instead of refusing the file, which would disable raid scoring.
// Any other unknown profile is still refused.
var formerForeverProfiles = map[string]string{
	"PALADIN.shockadin":       "PALADIN",
	"SHAMAN.enhancement_tank": "SHAMAN",
	"MAGE.battlemage_frost":   "MAGE",
	"MAGE.battlemage_fire":    "MAGE",
	"MAGE.battlemage_arcane":  "MAGE",
}

// maxSafeCount is the largest count the site reads exactly (2^53-1). A part's
// evidence carries a cell's entries to it.
const maxSafeCount = math.MaxInt64 >> 10

// CheckForever reads a snapshot with this config's own loader, without
// installing it.
func (c *Config) CheckForever(raw []byte) (*ForeverBaseline, error) {
	return decodeForever(raw, c.readOnly())
}

func decodeForever(raw []byte, c *Config) (*ForeverBaseline, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := uniqueKeys(d, raw, "$"); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("$: expected exactly one JSON value")
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(raw, &root) == nil {
		for key := range root { // any letter case: the named refusal, not unknown-field
			if strings.EqualFold(key, "min_entries") {
				return nil, ErrForeverSnapshotThreshold
			}
		}
	}
	if err := requiredShape(raw, reflect.TypeOf(ForeverBaseline{}), "$"); err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	for _, key := range []string{"date", "build"} {
		if v, ok := fields[key]; ok && bytes.Equal(v, []byte(`""`)) {
			return nil, fmt.Errorf("%s: cannot be empty", key)
		}
	}
	// An explicit empty source would read as absent (foreverlogs): refuse it.
	var rawBosses []map[string]json.RawMessage
	if err := json.Unmarshal(fields["bosses"], &rawBosses); err != nil {
		return nil, err
	}
	for i, v := range rawBosses {
		if s, ok := v["source"]; ok && bytes.Equal(s, []byte(`""`)) {
			return nil, fmt.Errorf("bosses[%d].source: cannot be empty", i)
		}
	}
	// An explicit null would read as absent: refuse it.
	var rawCells []map[string]json.RawMessage
	if err := json.Unmarshal(fields["cells"], &rawCells); err != nil {
		return nil, err
	}
	for i, v := range rawCells {
		for _, key := range []string{"p90", "pooled"} {
			if s, ok := v[key]; ok && bytes.Equal(s, []byte("null")) {
				return nil, fmt.Errorf("cells[%d].%s: cannot be null", i, key)
			}
		}
	}
	if c.Scoring.ForeverBaseline == nil {
		return nil, fmt.Errorf("forever_baseline: policy not configured")
	}
	var b ForeverBaseline
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, err
	}
	if b.Schema != 1 {
		return nil, fmt.Errorf("schema: unsupported baseline format")
	}
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\.[1-9][0-9]*$`).MatchString(b.Version) {
		return nil, fmt.Errorf("version: expected dated revision")
	}
	if _, err := time.Parse(time.DateOnly, strings.Split(b.Version, ".")[0]); err != nil {
		return nil, fmt.Errorf("version: invalid date")
	}
	// fetchedUtc in the manual export is a calendar date, not a timestamp.
	if _, err := time.Parse(time.DateOnly, b.Source.FetchedUTC); err != nil {
		return nil, fmt.Errorf("source.fetchedUtc: invalid date")
	}
	// The version names the day the snapshot was fetched.
	if strings.Split(b.Version, ".")[0] != b.Source.FetchedUTC {
		return nil, fmt.Errorf("version: date differs from source.fetchedUtc")
	}
	if b.Date == "" {
		b.Date = b.Source.FetchedUTC
	}
	if _, err := time.Parse(time.DateOnly, b.Date); err != nil || b.Date != b.Source.FetchedUTC {
		return nil, fmt.Errorf("date: invalid or differs from source.fetchedUtc")
	}
	if b.Build != "" && !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(b.Build) {
		return nil, fmt.Errorf("build: expected client version.build")
	}
	// The file names its provider by an exact pair: Forever Logs with a
	// foreverlogs.gg URL (kept as the rollback path), or Warcraft Logs with
	// a forever.warcraftlogs.com URL. Each provider states its own damage mode.
	wcl := false
	switch {
	case attributed(b.Source, "Forever Logs", "https://foreverlogs.gg"):
		if b.Source.Filters.DamageMode != "standard" {
			return nil, fmt.Errorf("source.filters.damageMode: expected standard")
		}
	case attributed(b.Source, "Warcraft Logs", "https://forever.warcraftlogs.com"):
		wcl = true
		if b.Source.Filters.DamageMode != "all-enemies" {
			return nil, fmt.Errorf("source.filters.damageMode: expected all-enemies")
		}
	default:
		return nil, fmt.Errorf("source: expected Forever Logs or Warcraft Logs attribution")
	}
	// An empty Warcraft Logs file would replace the cache and drop every
	// outside comparison at once; refusing it keeps the file the app has.
	if wcl && len(b.Bosses) == 0 {
		return nil, fmt.Errorf("bosses: a Warcraft Logs file needs at least one boss")
	}
	if wcl && len(b.Cells) == 0 {
		return nil, fmt.Errorf("cells: a Warcraft Logs file needs at least one cell")
	}
	bosses := map[int64]bool{}
	encounters := map[int64]bool{}
	for i, v := range b.Bosses {
		if v.BossID <= 0 || bosses[v.BossID] || v.Kills < 0 || strings.TrimSpace(v.Name) == "" {
			return nil, fmt.Errorf("bosses[%d]: invalid or duplicate boss", i)
		}
		if v.Kills > maxSafeCount {
			return nil, fmt.Errorf("bosses[%d].kills: above %d", i, int64(maxSafeCount))
		}
		bosses[v.BossID] = true
		switch v.Source {
		case "", ForeverSourceForeverLogs, ForeverSourceWarcraftLogs:
		default:
			return nil, fmt.Errorf("bosses[%d].source: expected %s or %s", i, ForeverSourceWarcraftLogs, ForeverSourceForeverLogs)
		}
		// An absent source reads as foreverlogs, so a Warcraft Logs file names
		// warcraftlogs on every boss and never writes the forever-logs label.
		if wcl && v.Source != ForeverSourceWarcraftLogs {
			return nil, fmt.Errorf("bosses[%d].source: expected warcraftlogs in a Warcraft Logs file", i)
		}
		// A Forever Logs file holds standard-mode numbers, so it never labels
		// a boss warcraftlogs: nights would credit Warcraft Logs with them.
		if !wcl && v.Source == ForeverSourceWarcraftLogs {
			return nil, fmt.Errorf("bosses[%d].source: expected foreverlogs in a Forever Logs file", i)
		}
		if v.EncounterID != nil {
			id := *v.EncounterID
			// 3063 intentionally maps to two source bosses and is never calibrated.
			if id <= 0 || encounters[id] && !slices.Contains(c.Scoring.ForeverBaseline.ExcludedEncounters, id) {
				return nil, fmt.Errorf("bosses[%d].encounterId: ambiguous or invalid", i)
			}
			encounters[id] = true
		}
	}
	seen := map[string]bool{}
	for i, v := range b.Cells {
		if !bosses[v.BossID] {
			return nil, fmt.Errorf("cells[%d].bossId: unknown boss", i)
		}
		if v.Metric != "dps" && v.Metric != "hps" && !ShareMetric(v.Metric) {
			return nil, fmt.Errorf("cells[%d].metric: unknown metric", i)
		}
		if math.IsNaN(v.Median) || math.IsInf(v.Median, 0) || v.Median < 0 {
			return nil, fmt.Errorf("cells[%d].median: must be finite and non-negative", i)
		}
		if math.IsNaN(v.P75) || math.IsInf(v.P75, 0) || v.P75 < v.Median {
			return nil, fmt.Errorf("cells[%d].p75: must be finite and at least median", i)
		}
		if err := v.checkShare(wcl); err != nil {
			return nil, fmt.Errorf("cells[%d]%w", i, err)
		}
		if v.Entries < 0 {
			return nil, fmt.Errorf("cells[%d].entries: must be non-negative", i)
		}
		if v.Entries > maxSafeCount {
			return nil, fmt.Errorf("cells[%d].entries: above %d", i, int64(maxSafeCount))
		}
		if strings.TrimSpace(v.Class) == "" || strings.TrimSpace(v.Spec) == "" {
			return nil, fmt.Errorf("cells[%d]: class and spec required", i)
		}
		key := fmt.Sprintf("%d/%s/%s/%s", v.BossID, v.Metric, v.Class, v.Spec)
		if seen[key] {
			return nil, fmt.Errorf("cells[%d]: duplicate cell", i)
		}
		seen[key] = true
		if v.Profile != nil {
			p, ok := c.Profile(*v.Profile)
			class, former := p.ClassName, false
			if !ok {
				class, former = formerForeverProfiles[*v.Profile]
			}
			if !(ok || former) || !strings.EqualFold(class, v.Class) {
				return nil, fmt.Errorf("cells[%d].profile: unknown or mismatched profile", i)
			}
			key = fmt.Sprintf("profile/%d/%s/%s", v.BossID, v.Metric, *v.Profile)
			if seen[key] {
				return nil, fmt.Errorf("cells[%d].profile: duplicate mapped cell", i)
			}
			seen[key] = true
			if former {
				// Checked as it was when valid, then kept as an unmapped cell.
				b.Cells[i].Profile = nil
			}
		}
	}
	return &b, nil
}

// attributed reports whether src is the exact name with host either bare or
// followed by a "/" path.
func attributed(src ForeverSource, name, host string) bool {
	return src.Name == name && (src.URL == host || strings.HasPrefix(src.URL, host+"/"))
}

// ForeverCell returns only usable spec+boss cells. Thin, unmapped, split and
// zero-median cells retain role scoring; a zero denominator cannot calibrate.
func (c *Config) ForeverCell(encounter int64, profile, metric string) (ForeverCell, string, bool) {
	c = c.readOnly()
	b := c.Forever
	if b == nil || c.Scoring.ForeverBaseline == nil || slices.Contains(c.Scoring.ForeverBaseline.ExcludedEncounters, encounter) || profile == "" {
		return ForeverCell{}, "", false
	}
	if _, ok := c.Profile(profile); !ok {
		return ForeverCell{}, "", false
	}
	var boss int64
	for _, v := range b.Bosses {
		if v.EncounterID != nil && *v.EncounterID == encounter {
			boss = v.BossID
			break
		}
	}
	if boss == 0 {
		return ForeverCell{}, "", false
	}
	for _, v := range b.Cells {
		if v.BossID == boss && v.Metric == metric && v.Profile != nil && *v.Profile == profile && v.Entries >= int64(c.Scoring.ForeverBaseline.MinEntries) && v.Median > 0 {
			return v.clone(), b.Date, true
		}
	}
	return ForeverCell{}, "", false
}

// ForeverSource is the provider of a snapshot boss's cells (ForeverSourceForeverLogs
// when the boss names none), or "" when there is no snapshot or no such boss.
func (c *Config) ForeverSource(bossID int64) string {
	c = c.readOnly()
	if c.Forever == nil {
		return ""
	}
	for _, v := range c.Forever.Bosses {
		if v.BossID == bossID {
			if v.Source == "" {
				return ForeverSourceForeverLogs
			}
			return v.Source
		}
	}
	return ""
}
