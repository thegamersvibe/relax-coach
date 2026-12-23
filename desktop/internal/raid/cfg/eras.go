package cfg

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"path"
	"reflect"
	"slices"
	"time"
)

// erasIndexName is the optional table of dated snapshots: which one a raid
// night is compared with, by the UTC start of the night. The folder is private
// like baseline-forever.json and is only installed with the worker. Without
// the folder every night uses baseline-forever.json; with it the index must be
// readable, and baseline-forever.json is not read.
const (
	erasFolderName = "eras"
	erasIndexName  = erasFolderName + "/index.json"
)

type erasIndex struct {
	Schema int      `json:"schema"`
	Eras   []eraRow `json:"eras"`
}

// eraRow is one game version. From counts and Until does not; only the first
// From and the last Until are empty (no limit). KillsThrough is the last kill
// in the file, for the operator; it is checked but scores nothing.
type eraRow struct {
	From         string `json:"from"`
	Until        string `json:"until"`
	File         string `json:"file"`
	Version      string `json:"version"`
	SHA256       string `json:"sha256"`
	KillsThrough string `json:"kills_through"`
}

// eraTable is the checked table. It is never changed after loading, so config
// copies share it.
type eraTable struct {
	sha256 string // of eras/index.json
	rows   []era
}
type era struct {
	from, until int64 // UTC ms, from included and until not
	baseline    *ForeverBaseline
}

func (c *Config) loadEras(files fs.FS) error {
	// The listing, not the read, says whether the folder is there: a broken
	// link reads as "does not exist" but is listed.
	names, err := fs.ReadDir(files, ".")
	if err != nil {
		return fmt.Errorf("%s: %w", erasIndexName, err)
	}
	if !slices.ContainsFunc(names, func(d fs.DirEntry) bool { return d.Name() == erasFolderName }) {
		return nil
	}
	raw, err := fs.ReadFile(files, erasIndexName)
	if err == nil {
		c.eras, err = c.decodeEras(files, raw)
	}
	if err != nil {
		return fmt.Errorf("%s: the eras folder needs a readable index: %w", erasIndexName, err)
	}
	return nil
}

func (c *Config) decodeEras(files fs.FS, raw []byte) (*eraTable, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := uniqueKeys(d, raw, "$"); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("$: expected exactly one JSON value")
	}
	if err := requiredShape(raw, reflect.TypeOf(erasIndex{}), "$"); err != nil {
		return nil, err
	}
	var index erasIndex
	if err := json.Unmarshal(raw, &index); err != nil {
		return nil, err
	}
	if index.Schema != 1 {
		return nil, fmt.Errorf("unsupported schema %d (reader supports 1)", index.Schema)
	}
	if len(index.Eras) == 0 {
		return nil, fmt.Errorf("eras: at least one row is required")
	}
	table := &eraTable{sha256: hexSHA256(raw)}
	last := len(index.Eras) - 1
	for i, r := range index.Eras {
		row := era{from: math.MinInt64, until: math.MaxInt64}
		var err error
		if (r.From == "") != (i == 0) || (r.Until == "") != (i == last) {
			return nil, fmt.Errorf("eras[%d]: only the first from and the last until are empty", i)
		}
		if i > 0 {
			if r.From != index.Eras[i-1].Until {
				return nil, fmt.Errorf("eras[%d].from: must equal the until before it", i)
			}
			row.from = table.rows[i-1].until
		}
		if i < last {
			if row.until, err = eraTime(r.Until); err != nil {
				return nil, fmt.Errorf("eras[%d].until: %w", i, err)
			}
		}
		if row.until <= row.from {
			return nil, fmt.Errorf("eras[%d]: until must be after from", i)
		}
		if _, err := eraTime(r.KillsThrough); err != nil {
			return nil, fmt.Errorf("eras[%d].kills_through: %w", i, err)
		}
		if row.baseline, err = c.eraBaseline(files, r); err != nil {
			return nil, fmt.Errorf("eras[%d]: %w", i, err)
		}
		table.rows = append(table.rows, row)
	}
	return table, nil
}

// eraBaseline reads a row's file: a plain name beside the index, the exact
// bytes the row names, through the ordinary snapshot loader.
func (c *Config) eraBaseline(files fs.FS, r eraRow) (*ForeverBaseline, error) {
	if r.File != path.Base(r.File) {
		return nil, fmt.Errorf("file %q: expected a file name in this folder", r.File)
	}
	raw, err := fs.ReadFile(files, path.Join(path.Dir(erasIndexName), r.File))
	if err != nil {
		return nil, err
	}
	if hexSHA256(raw) != r.SHA256 {
		return nil, fmt.Errorf("file %q: sha256 differs", r.File)
	}
	b, err := decodeForever(raw, c)
	if err != nil {
		return nil, fmt.Errorf("file %q: %w", r.File, err)
	}
	if b.Version != r.Version {
		return nil, fmt.Errorf("file %q: version differs", r.File)
	}
	return b, nil
}

// ForRun is the config for one night, by the start of its first boss pull
// (fights.Run.FirstPull): startMs is the log's local clock, offsetH its UTC
// offset. With a table, Forever is a copy
// of that row's snapshot, whatever baseline-forever.json holds; without one
// the config is returned as it is.
func (c *Config) ForRun(startMs int64, offsetH int8) Config {
	table := c.readOnly().eras
	if table == nil {
		return *c
	}
	out := c.Snapshot() // detached: lookups read this copy, not c's
	out.Forever = table.at(UTCMs(startMs, offsetH)).baseline.clone()
	return out
}

// UTCMs is a log's local clock time in UTC.
func UTCMs(localMs int64, offsetH int8) int64 {
	return localMs - int64(offsetH)*time.Hour.Milliseconds()
}

// at is the row holding a UTC time; the checked rows cover all of them.
func (t *eraTable) at(utcMs int64) era {
	for _, row := range t.rows {
		if utcMs < row.until {
			return row
		}
	}
	return t.rows[len(t.rows)-1]
}

// SameEra reports whether two UTC times fall in one row of the table; always
// true without one.
func (c *Config) SameEra(a, b int64) bool {
	table := c.readOnly().eras
	return table == nil || table.at(a).from == table.at(b).from
}

// Pin holds the config to the row of one UTC time: ForRun then gives that
// row's snapshot for any start. The table's identity stays. It is for a night
// whose sources' clocks fall on two sides of a change.
func (c *Config) Pin(utcMs int64) Config {
	table := c.readOnly().eras
	if table == nil {
		return *c
	}
	out := c.Snapshot()
	out.eras = &eraTable{sha256: table.sha256, rows: []era{{math.MinInt64, math.MaxInt64, table.at(utcMs).baseline}}}
	return out
}

// ErasSHA256 identifies the loaded table by its index, which names every
// snapshot's own sha256; "" without a table.
func (c *Config) ErasSHA256() string {
	if table := c.readOnly().eras; table != nil {
		return table.sha256
	}
	return ""
}

func eraTime(s string) (int64, error) {
	const layout = "2006-01-02T15:04:05Z"
	t, err := time.Parse(layout, s)
	if err != nil || t.Format(layout) != s {
		return 0, fmt.Errorf("expected a UTC time like %s", layout)
	}
	return t.UnixMilli(), nil
}

func hexSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
