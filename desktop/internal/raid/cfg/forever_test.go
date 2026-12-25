package cfg_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// foreverFiles is the class sample plus the synthetic snapshot.
func foreverFiles(t *testing.T) fstest.MapFS {
	t.Helper()
	return withForeverFile(t, sampleConfig(t))
}

// shippedForeverFiles is the whole shipped rule set plus the same snapshot.
func shippedForeverFiles(t *testing.T) fstest.MapFS {
	t.Helper()
	return withForeverFile(t, mapConfig(t))
}

func withForeverFile(t *testing.T, files fstest.MapFS) fstest.MapFS {
	t.Helper()
	b, err := os.ReadFile("testdata/baseline-forever-synthetic.json")
	if err != nil {
		t.Fatal(err)
	}
	files["baseline-forever.json"] = &fstest.MapFile{Data: b}
	return files
}

func TestForeverLoadAndMissing(t *testing.T) {
	t.Parallel()
	files := shippedForeverFiles(t)
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	cell, date, ok := c.ForeverCell(3062, "WARRIOR.fury", "dps")
	if !ok || cell.Median != 200 || cell.Entries != 15 || date != "2026-01-02" {
		t.Fatalf("cell=%+v date=%q ok=%v", cell, date, ok)
	}
	if c.Scoring.ForeverBaseline.MinEntries != 15 || c.Forever.Build != "1.2.3.45678" {
		t.Fatal("default or build lost")
	}
	delete(files, "baseline-forever.json")
	missing, err := cfg.LoadFS(files)
	if err != nil || missing.Forever != nil {
		t.Fatalf("missing file: %v", err)
	}
	if !reflect.DeepEqual(missing.Snapshot(), load(t, seedDir).Snapshot()) {
		t.Fatal("absent file changed config")
	}
}
func TestForeverMalformedNamed(t *testing.T) {
	t.Parallel()
	files := foreverFiles(t)
	files["baseline-forever.json"].Data = []byte(`{"schema":1,"surprise":true}`)
	got, err := cfg.LoadFS(files)
	if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), "baseline-forever.json") {
		t.Fatalf("not named refusal: %v", err)
	}
}

type foreverDenied struct{ fs.FS }

func (f foreverDenied) Open(name string) (fs.File, error) {
	if name == "baseline-forever.json" {
		return nil, fs.ErrPermission
	}
	return f.FS.Open(name)
}
func TestForeverSchemaRefusals(t *testing.T) {
	t.Parallel()
	tests := map[string]func(map[string]any){
		"unknown root":       func(v map[string]any) { v["extra"] = 1 },
		"unknown source":     func(v map[string]any) { v["source"].(map[string]any)["extra"] = 1 },
		"unknown boss":       func(v map[string]any) { v["bosses"].([]any)[0].(map[string]any)["extra"] = 1 },
		"unknown cell":       func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["extra"] = 1 },
		"unknown profile":    func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["profile"] = "WARRIOR.unknown" },
		"negative median":    func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["median"] = -1 },
		"negative entries":   func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["entries"] = -1 },
		"missing entries":    func(v map[string]any) { delete(v["cells"].([]any)[0].(map[string]any), "entries") },
		"null cells":         func(v map[string]any) { v["cells"] = nil },
		"bad date":           func(v map[string]any) { v["date"] = "2026-02-30" },
		"empty date":         func(v map[string]any) { v["date"] = "" },
		"date mismatch":      func(v map[string]any) { v["date"] = "2026-02-03" },
		"bad build":          func(v map[string]any) { v["build"] = "invented" },
		"empty build":        func(v map[string]any) { v["build"] = "" },
		"zero threshold":     func(v map[string]any) { v["min_entries"] = 0 },
		"negative threshold": func(v map[string]any) { v["min_entries"] = -1 },
		"duplicate cell":     func(v map[string]any) { v["cells"] = append(v["cells"].([]any), v["cells"].([]any)[0]) },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			files := foreverFiles(t)
			var v map[string]any
			if err := json.Unmarshal(files["baseline-forever.json"].Data, &v); err != nil {
				t.Fatal(err)
			}
			change(v)
			b, _ := json.Marshal(v)
			files["baseline-forever.json"].Data = b
			got, err := cfg.LoadFS(files)
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) {
				t.Fatalf("malformed admitted: %v", err)
			}
		})
	}
	for _, edit := range []func(string) string{
		func(s string) string { return s + "{}" },
		func(s string) string { return strings.Replace(s, `"schema": 1`, `"schema":1,"schema":1`, 1) },
		func(s string) string { return strings.Replace(s, `"entries": 15`, `"Entries":15`, 1) },
	} {
		files := foreverFiles(t)
		files["baseline-forever.json"].Data = []byte(edit(string(files["baseline-forever.json"].Data)))
		if _, err := cfg.LoadFS(files); !errors.Is(err, cfg.ErrForeverBaseline) {
			t.Fatal("strict JSON bypass", err)
		}
	}
}
func TestForeverConfiguredPolicy(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, policy string
		bad          bool
	}{
		{"threshold", `{"min_entries":16,"excluded_encounters":[3063]}`, false},
		{"zero", `{"min_entries":0,"excluded_encounters":[3063]}`, true},
		{"negative id", `{"min_entries":15,"excluded_encounters":[-1]}`, true},
		{"duplicate id", `{"min_entries":15,"excluded_encounters":[3063,3063]}`, true},
		{"unknown key", `{"min_entries":15,"excluded_encounters":[3063],"other":1}`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := foreverFiles(t)
			var scoring map[string]json.RawMessage
			json.Unmarshal(files["scoring.json"].Data, &scoring)
			scoring["forever_baseline"] = json.RawMessage(test.policy)
			files["scoring.json"].Data, _ = json.Marshal(scoring)
			c, err := cfg.LoadFS(files)
			if test.bad {
				if c != nil || err == nil {
					t.Fatal("invalid policy admitted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, _, ok := c.ForeverCell(3062, "WARRIOR.fury", "dps"); ok {
				t.Fatal("config threshold ignored")
			}
			view := c.Snapshot()
			view.Scoring.ForeverBaseline.ExcludedEncounters[0] = 3062
			if c.Snapshot().Scoring.ForeverBaseline.ExcludedEncounters[0] != 3063 {
				t.Fatal("policy aliased")
			}
		})
	}
}
func TestForeverLookupOwnershipAndRawExport(t *testing.T) {
	t.Parallel()
	files := foreverFiles(t)
	var v map[string]any
	json.Unmarshal(files["baseline-forever.json"].Data, &v)
	delete(v, "date")
	delete(v, "build")
	v["cells"].([]any)[0].(map[string]any)["class"] = "Warrior"
	b, _ := json.Marshal(v)
	files["baseline-forever.json"].Data = b
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	if c.Forever.Date != "2026-01-02" || c.Forever.Build != "" {
		t.Fatal("raw export metadata")
	}
	for _, test := range []struct {
		enc          int64
		spec, metric string
	}{
		{3063, "WARRIOR.fury", "dps"}, {999, "WARRIOR.fury", "dps"}, {3062, "", "dps"},
		{3062, "PALADIN.justicar", "dps"}, {3062, "WARRIOR.gladiator", "dps"}, {3062, "WARRIOR.fury", "hps"},
	} {
		if _, _, ok := c.ForeverCell(test.enc, test.spec, test.metric); ok {
			t.Fatal("unexpected mapped cell")
		}
	}
	c.Forever.Cells[0].Median = 1
	view := c.Snapshot()
	view.Forever.Cells[0].Median = 2
	*view.Forever.Cells[0].Profile = "bad"
	*view.Forever.Bosses[0].EncounterID = 1
	cell, _, ok := c.ForeverCell(3062, "WARRIOR.fury", "dps")
	if !ok || cell.Median != 200 {
		t.Fatal("snapshot alias")
	}
	*cell.Profile = "bad"
	if _, _, ok := c.ForeverCell(3062, "WARRIOR.fury", "dps"); !ok {
		t.Fatal("lookup alias")
	}
	var scoring map[string]any
	if err := json.Unmarshal(files["scoring.json"].Data, &scoring); err != nil {
		t.Fatal(err)
	}
	scoring["forever_baseline"].(map[string]any)["min_entries"] = 16
	b, _ = json.Marshal(scoring)
	files["scoring.json"].Data = b
	next, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := next.ForeverCell(3062, "WARRIOR.fury", "dps"); ok {
		t.Fatal("threshold ignored")
	}
	if _, _, ok := next.ForeverCell(3062, "PRIEST.holy", "hps"); !ok {
		t.Fatal("hps missing")
	}
}
func TestForeverReadErrorIsNotMissing(t *testing.T) {
	t.Parallel()
	got, err := cfg.LoadFS(foreverDenied{mapConfig(t)})
	if got != nil || !errors.Is(err, fs.ErrPermission) || !errors.Is(err, cfg.ErrForeverBaseline) {
		t.Fatalf("read error hidden: %v", err)
	}
}
