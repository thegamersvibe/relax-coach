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

// MeleeFileName is the W3 melee-cell snapshot: a file of its own beside
// baseline-forever.json, never inside it. Every shipped app refuses an
// unknown field or metric in baseline-forever.json, so melee data there
// would freeze older apps on their cached cells; this file they never read.
const MeleeFileName = "baseline-melee.json"

// ErrMeleeBaseline identifies a refused melee snapshot; only absence is benign.
var ErrMeleeBaseline = errors.New(MeleeFileName)

// The two melee metrics: avoided boss swings per boss swing, and crit or
// crushing landed boss hits per landed boss hit (15 Dec plan B+3).
const (
	MeleeMetricAvoided   = "avoided"
	MeleeMetricCritCrush = "crit_crush"
)

// MeleeBaseline is the dated melee-cell snapshot (schema 1). Each cell is one
// encounter and tank profile: the median over its kills of that tank's
// per-kill rate, and how many kills it was taken from.
type MeleeBaseline struct {
	Schema  int         `json:"schema"`
	Version string      `json:"version"`
	Source  MeleeSource `json:"source"`
	Cells   []MeleeCell `json:"cells"`
}

type MeleeSource struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	FetchedUTC string `json:"fetchedUtc"`
}

type MeleeCell struct {
	EncounterID int64   `json:"encounterId"`
	Profile     string  `json:"profile"`
	Metric      string  `json:"metric"`
	Median      float64 `json:"median"`
	Kills       int64   `json:"kills"`
}

func (b *MeleeBaseline) clone() *MeleeBaseline {
	if b == nil {
		return nil
	}
	out := *b
	out.Cells = slices.Clone(b.Cells)
	return &out
}

func (c *Config) loadMelee(files fs.FS) error {
	raw, err := fs.ReadFile(files, MeleeFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrMeleeBaseline, err)
	}
	b, err := DecodeMelee(raw, c)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrMeleeBaseline, err)
	}
	c.Melee = b
	return nil
}

var meleeVersion = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\.[1-9][0-9]*$`)

// DecodeMelee is the one validator of melee-cell bytes, against c's rules:
// one JSON value, no duplicate or unknown keys, every field present, schema
// 1, a dated version naming the fetch day, an https source, and cells with a
// known profile, a melee metric, a rate in [0, 1) and no duplicates. Without
// scoring.json tank_survival nothing could read the cells: refused.
func DecodeMelee(raw []byte, c *Config) (*MeleeBaseline, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := uniqueKeys(d, raw, "$"); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("$: expected exactly one JSON value")
	}
	if err := requiredShape(raw, reflect.TypeOf(MeleeBaseline{}), "$"); err != nil {
		return nil, err
	}
	if c.Scoring.TankSurvival == nil {
		return nil, fmt.Errorf("tank_survival: policy not configured")
	}
	var b MeleeBaseline
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, err
	}
	if b.Schema != 1 {
		return nil, fmt.Errorf("schema: unsupported melee format")
	}
	if !meleeVersion.MatchString(b.Version) {
		return nil, fmt.Errorf("version: expected dated revision")
	}
	if _, err := time.Parse(time.DateOnly, b.Source.FetchedUTC); err != nil {
		return nil, fmt.Errorf("source.fetchedUtc: invalid date")
	}
	if strings.Split(b.Version, ".")[0] != b.Source.FetchedUTC {
		return nil, fmt.Errorf("version: date differs from source.fetchedUtc")
	}
	if strings.TrimSpace(b.Source.Name) == "" || !strings.HasPrefix(b.Source.URL, "https://") {
		return nil, fmt.Errorf("source: name and an https url required")
	}
	seen := map[string]bool{}
	for i, v := range b.Cells {
		if v.EncounterID <= 0 {
			return nil, fmt.Errorf("cells[%d].encounterId: must be positive", i)
		}
		if _, ok := c.Profile(v.Profile); !ok {
			return nil, fmt.Errorf("cells[%d].profile: unknown profile", i)
		}
		if v.Metric != MeleeMetricAvoided && v.Metric != MeleeMetricCritCrush {
			return nil, fmt.Errorf("cells[%d].metric: unknown metric", i)
		}
		if math.IsNaN(v.Median) || !(v.Median >= 0 && v.Median < 1) {
			return nil, fmt.Errorf("cells[%d].median: a rate from 0 to below 1", i)
		}
		if v.Kills < 0 {
			return nil, fmt.Errorf("cells[%d].kills: must be non-negative", i)
		}
		key := fmt.Sprintf("%d/%s/%s", v.EncounterID, v.Profile, v.Metric)
		if seen[key] {
			return nil, fmt.Errorf("cells[%d]: duplicate cell", i)
		}
		seen[key] = true
	}
	return &b, nil
}

// MeleeCell is the usable median rate of one encounter's melee cell for a
// profile: none without a snapshot or tank_survival, under min_cell_kills
// kills, or at a zero median (it cannot calibrate).
func (c *Config) MeleeCell(encounter int64, profile, metric string) (float64, bool) {
	c = c.readOnly()
	if c.Melee == nil || c.Scoring.TankSurvival == nil || profile == "" {
		return 0, false
	}
	for _, v := range c.Melee.Cells {
		if v.EncounterID == encounter && v.Profile == profile && v.Metric == metric && v.Kills >= int64(c.Scoring.TankSurvival.MinCellKills) && v.Median > 0 {
			return v.Median, true
		}
	}
	return 0, false
}

// WithMelee is a copy of the loaded config with raw as its melee cells,
// checked against its own rules (DecodeMelee); c itself is untouched.
func (c *Config) WithMelee(raw []byte) (*Config, error) {
	inner := c.readOnly().clone()
	b, err := DecodeMelee(raw, &inner)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMeleeBaseline, err)
	}
	inner.Melee = b
	view := inner.clone()
	view.snapshot = &inner
	return &view, nil
}
