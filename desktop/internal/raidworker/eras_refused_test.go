package raidworker

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// eraFile is one row of a made-up eras/index.json with the file it names.
type eraFile struct {
	from, until, name string
	body              []byte
}

// eraBody is the frozen score_config baseline body under another version, as a
// Warcraft Logs file when wcl is set.
func eraBody(t *testing.T, version string, wcl bool) []byte {
	t.Helper()
	body := fixtureBytes(t, "baseline-body.json")
	if wcl {
		body = wclBaselineBody(t)
	}
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	date := version[:len("2026-01-02")]
	v["version"], v["date"] = version, date
	v["source"].(map[string]any)["fetchedUtc"] = date
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func eraIndex(t *testing.T, rows []eraFile) []byte {
	t.Helper()
	list := []map[string]string{}
	for _, r := range rows {
		var v struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(r.body, &v); err != nil {
			t.Fatal(err)
		}
		list = append(list, map[string]string{"from": r.from, "until": r.until, "file": r.name, "version": v.Version, "sha256": sum(r.body), "kills_through": "2026-01-01T00:00:00Z"})
	}
	b, err := json.Marshal(map[string]any{"schema": 1, "eras": list})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// eraRulesDir is a copy of rules/raid with the rows as its eras folder.
func eraRulesDir(t *testing.T, rows []eraFile) string {
	t.Helper()
	dir := rulesDirWithBaseline(t, fixtureBytes(t, "baseline-body.json"))
	if err := os.Remove(filepath.Join(dir, foreverFileName)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "eras"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if err := os.WriteFile(filepath.Join(dir, "eras", r.name), r.body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "eras", "index.json"), eraIndex(t, rows), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// eraRows is three made-up versions around the fixture night, whose run starts
// at 2026-01-02T16:00:01Z, its first line after the zone-in.
func eraRows(t *testing.T) []eraFile {
	t.Helper()
	return []eraFile{
		{"", "2026-01-02T16:00:00Z", "first.json", eraBody(t, "2026-02-01.1", false)},
		{"2026-01-02T16:00:00Z", "2026-01-03T12:00:00Z", "second.json", eraBody(t, "2026-02-09.2", true)},
		{"2026-01-03T12:00:00Z", "", "third.json", eraBody(t, "2026-02-11.1", true)},
	}
}

// A damaged table stops the worker with configuration_invalid whatever the
// site sends: no night is scored with other numbers.
func TestErasDamagedStopsWorker(t *testing.T) {
	for name, sc := range map[string]*fakeScoreConfig{"no_score_config": nil, "both_hosted": fixtureConfig(t), "none_saved": {}} {
		t.Run(name, func(t *testing.T) {
			f, c := scoreConfigSite(t, sc)
			c.RulesDir = eraRulesDir(t, eraRows(t))
			if err := os.WriteFile(filepath.Join(c.RulesDir, "eras", "second.json"), eraBody(t, "2026-02-09.2", false), 0600); err != nil {
				t.Fatal(err)
			}
			s, err := Run(context.Background(), c, io.Discard)
			if err != ErrConfig || s.Merged != 0 || f.starts != 0 || f.puts != 0 {
				t.Fatalf("err=%v merged=%d starts=%d puts=%d", err, s.Merged, f.starts, f.puts)
			}
		})
	}
}
