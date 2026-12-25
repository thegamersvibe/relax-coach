package cfg_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// eraRow is one row of eras/index.json as an operator writes it.
type eraRow struct {
	From         string `json:"from"`
	Until        string `json:"until"`
	File         string `json:"file"`
	Version      string `json:"version"`
	SHA256       string `json:"sha256"`
	KillsThrough string `json:"kills_through"`
}

func hexSum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// eraSnapshot is the made-up snapshot under another version and median.
func eraSnapshot(t *testing.T, version string, median float64) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(foreverFiles(t)["baseline-forever.json"].Data, &doc); err != nil {
		t.Fatal(err)
	}
	date := strings.Split(version, ".")[0]
	doc["version"], doc["date"] = version, date
	doc["source"].(map[string]any)["fetchedUtc"] = date
	cell := doc["cells"].([]any)[0].(map[string]any)
	cell["median"], cell["p75"] = median, median+50
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// eraFiles is the class sample with a three-row table over two made-up
// snapshots: the first file is used again after the second one's window.
func eraFiles(t *testing.T) (fstest.MapFS, []eraRow) {
	t.Helper()
	return withEras(t, sampleConfig(t))
}

func withEras(t *testing.T, files fstest.MapFS) (fstest.MapFS, []eraRow) {
	t.Helper()
	a, b := eraSnapshot(t, "2026-02-01.1", 210), eraSnapshot(t, "2026-02-09.2", 320)
	files["eras/a.json"], files["eras/b.json"] = &fstest.MapFile{Data: a}, &fstest.MapFile{Data: b}
	rows := []eraRow{
		{"", "2026-02-03T20:00:00Z", "a.json", "2026-02-01.1", hexSum(a), "2026-02-01T00:00:00Z"},
		{"2026-02-03T20:00:00Z", "2026-02-10T00:00:00Z", "b.json", "2026-02-09.2", hexSum(b), "2026-02-09T00:00:00Z"},
		{"2026-02-10T00:00:00Z", "", "a.json", "2026-02-01.1", hexSum(a), "2026-02-01T00:00:00Z"},
	}
	writeEras(t, files, rows)
	return files, rows
}

func writeEras(t *testing.T, files fstest.MapFS, rows []eraRow) {
	t.Helper()
	b, err := json.Marshal(map[string]any{"schema": 1, "eras": rows})
	if err != nil {
		t.Fatal(err)
	}
	files["eras/index.json"] = &fstest.MapFile{Data: b}
}

// A present table is checked whole: any damage refuses the config, and the
// error names the table. It never falls back to another file's numbers.
func TestErasRefused(t *testing.T) {
	t.Parallel()
	index := func(edit func([]eraRow) []eraRow) func(*testing.T, fstest.MapFS, []eraRow) {
		return func(t *testing.T, files fstest.MapFS, rows []eraRow) { writeEras(t, files, edit(rows)) }
	}
	raw := func(text string) func(*testing.T, fstest.MapFS, []eraRow) {
		return func(_ *testing.T, files fstest.MapFS, _ []eraRow) { files["eras/index.json"].Data = []byte(text) }
	}
	replace := func(old, new string) func(*testing.T, fstest.MapFS, []eraRow) {
		return func(t *testing.T, files fstest.MapFS, _ []eraRow) {
			f := files["eras/index.json"]
			if !strings.Contains(string(f.Data), old) {
				t.Fatalf("fixture has no %q", old)
			}
			f.Data = []byte(strings.Replace(string(f.Data), old, new, 1))
		}
	}
	for name, damage := range map[string]func(*testing.T, fstest.MapFS, []eraRow){
		"gap":             index(func(r []eraRow) []eraRow { r[1].From = "2026-02-03T20:00:01Z"; return r }),
		"overlap":         index(func(r []eraRow) []eraRow { r[1].From = "2026-02-03T19:59:59Z"; return r }),
		"wrong_hash":      index(func(r []eraRow) []eraRow { r[1].SHA256 = r[0].SHA256; return r }),
		"bad_hash":        index(func(r []eraRow) []eraRow { r[1].SHA256 = strings.ToUpper(r[1].SHA256); return r }),
		"wrong_version":   index(func(r []eraRow) []eraRow { r[1].Version = "2026-02-09.1"; return r }),
		"missing_file":    func(_ *testing.T, files fstest.MapFS, _ []eraRow) { delete(files, "eras/b.json") },
		"second_open_end": index(func(r []eraRow) []eraRow { r[1].Until = ""; return r }),
		"open_start":      index(func(r []eraRow) []eraRow { r[1].From = ""; return r }),
		"closed_first":    index(func(r []eraRow) []eraRow { r[0].From = "2026-01-01T00:00:00Z"; return r }),
		"closed_last":     index(func(r []eraRow) []eraRow { r[2].Until = "2026-03-01T00:00:00Z"; return r }),
		"empty_row":       index(func(r []eraRow) []eraRow { r[1].Until, r[2].From = r[1].From, r[1].From; return r }),
		"backward_row": index(func(r []eraRow) []eraRow {
			r[1].Until, r[2].From = "2026-02-01T00:00:00Z", "2026-02-01T00:00:00Z"
			return r
		}),
		"not_utc": index(func(r []eraRow) []eraRow {
			r[1].Until, r[2].From = "2026-02-10T00:00:00+04:00", "2026-02-10T00:00:00+04:00"
			return r
		}),
		"bad_kills_through":  index(func(r []eraRow) []eraRow { r[1].KillsThrough = ""; return r }),
		"no_rows":            index(func([]eraRow) []eraRow { return []eraRow{} }),
		"path_leaves_folder": index(func(r []eraRow) []eraRow { r[1].File = "../eras/b.json"; return r }),
		"index_as_a_file":    index(func(r []eraRow) []eraRow { r[1].File = "index.json"; return r }),
		"file_refused_by_the_loader": func(t *testing.T, files fstest.MapFS, rows []eraRow) {
			files["eras/b.json"].Data = []byte(strings.Replace(string(files["eras/b.json"].Data), `"kills":25`, `"kills":-1`, 1))
			rows[1].SHA256 = hexSum(files["eras/b.json"].Data)
			writeEras(t, files, rows)
		},
		"empty_index":   raw(""),
		"null_rows":     raw(`{"schema":1,"eras":null}`),
		"two_values":    raw(`{"schema":1,"eras":[]} {}`),
		"other_schema":  replace(`"schema":1`, `"schema":2`),
		"unknown_key":   replace(`"schema":1`, `"schema":1,"surprise":1`),
		"unknown_field": replace(`"kills_through"`, `"surprise":"","kills_through"`),
		"missing_field": replace(`"from":"",`, ``),
		"duplicate_key": replace(`"schema":1`, `"schema":1,"schema":1`),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files, rows := eraFiles(t)
			if _, err := cfg.LoadFS(files); err != nil {
				t.Fatalf("control: the whole table is refused: %v", err)
			}
			damage(t, files, rows)
			got, err := cfg.LoadFS(files)
			if got != nil || err == nil || !strings.Contains(err.Error(), "eras/index.json") {
				t.Fatalf("damaged table: config=%v err=%v", got != nil, err)
			}
		})
	}
	// Only an absent index means "no table"; one that cannot be read does not.
	files, _ := eraFiles(t)
	if got, err := cfg.LoadFS(erasDenied{files}); got != nil || err == nil || !strings.Contains(err.Error(), "eras/index.json") {
		t.Fatalf("unreadable index: config=%v err=%v", got != nil, err)
	}
}

type erasDenied struct{ fs.FS }

func (f erasDenied) Open(name string) (fs.File, error) {
	if name == "eras/index.json" {
		return nil, fs.ErrPermission
	}
	return f.FS.Open(name)
}

// Without the folder the config is the one every app, test and public checkout
// has today.
func TestErasAbsentIsToday(t *testing.T) {
	t.Parallel()
	files, _ := withEras(t, mapConfig(t))
	for _, name := range []string{"index.json", "a.json", "b.json"} {
		delete(files, "eras/"+name)
	}
	got, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Snapshot(), load(t, seedDir).Snapshot()) {
		t.Fatal("no eras folder changed the config")
	}
}

// ForRun turns the log's local clock into UTC and takes the row holding it:
// from counts, until does not. The copy's lookups read the picked snapshot.
func TestForRunPicksRow(t *testing.T) {
	t.Parallel()
	files, _ := eraFiles(t)
	files["baseline-forever.json"] = &fstest.MapFile{Data: eraSnapshot(t, "2026-03-01.1", 900)}
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	if c.ErasSHA256() != hexSum(files["eras/index.json"].Data) {
		t.Fatalf("table identity %q", c.ErasSHA256())
	}
	first, second := time.Date(2026, 2, 3, 20, 0, 0, 0, time.UTC).UnixMilli(), time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC).UnixMilli()
	for _, tc := range []struct {
		utc  int64
		want string
	}{{0, "2026-02-01.1"}, {first - 1, "2026-02-01.1"}, {first, "2026-02-09.2"}, {first + 1, "2026-02-09.2"}, {second - 1, "2026-02-09.2"}, {second, "2026-02-01.1"}, {second + 1<<40, "2026-02-01.1"}} {
		for _, offset := range []int8{4, 0, -5} {
			got := c.ForRun(tc.utc+int64(offset)*3_600_000, offset)
			if got.Forever == nil || got.Forever.Version != tc.want || got.Snapshot().Forever.Version != tc.want {
				t.Fatalf("%d in UTC%+d: %+v, want %s", tc.utc, offset, got.Forever, tc.want)
			}
		}
	}
	if c.Forever != nil || c.Snapshot().Forever != nil {
		t.Fatal("ForRun changed the loaded config")
	}
}
