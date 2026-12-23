package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// workerWarcraftLogsConfig is workerAbsorbConfig with the synthetic
// snapshot made a Warcraft Logs file, so its mapped boss (42, encounter 3062)
// is attributed to warcraftlogs.
func workerWarcraftLogsConfig(t *testing.T) cfg.Config {
	t.Helper()
	files := fstest.MapFS{}
	names, err := filepath.Glob("../../../rules/raid/*.json")
	if err != nil || len(names) == 0 {
		t.Fatal("rules", err)
	}
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(name)] = &fstest.MapFile{Data: b}
	}
	raw, err := os.ReadFile("../raid/cfg/testdata/baseline-forever-synthetic.json")
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	// A Warcraft Logs file throughout: the loader refuses a warcraftlogs boss
	// in a Forever Logs file.
	src := v["source"].(map[string]any)
	src["name"], src["url"] = "Warcraft Logs", "https://forever.warcraftlogs.com/"
	src["filters"].(map[string]any)["damageMode"] = "all-enemies"
	for _, b := range v["bosses"].([]any) {
		b.(map[string]any)["source"] = "warcraftlogs"
	}
	if raw, err = json.Marshal(v); err != nil {
		t.Fatal(err)
	}
	files["baseline-forever.json"] = &fstest.MapFile{Data: raw}
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

// The raid worker's analyze path (engine.go) is the second night-file
// producer, so it passes score.WarcraftLogsReaderReady to
// Night.IncludeWarcraftLogsBaseline, never a fixed value. The site's night
// reader accepts only external:forever-logs, so until it also accepts
// external:warcraft-logs a warcraftlogs cell must not reach a night file: with
// the switch off the worker's night is the one scored with no snapshot.
// Hard-wiring the call site to true fails this test today; the assertion
// follows the constant, so it stays correct when it is flipped.
func TestEngineWarcraftLogsBaselineFollowsReleaseSwitch(t *testing.T) {
	c := workerWarcraftLogsConfig(t)
	if c.Forever == nil || c.ForeverSource(42) != "warcraftlogs" {
		t.Fatal("fixture: boss 42 is not attributed to warcraftlogs")
	}
	log := workerAbsorbLog(t, c, 0)
	runs, err := Analyze(context.Background(), bytes.NewReader(log), c)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs=%d err=%v", len(runs), err)
	}
	night := runs[0].Night.Bytes
	if got := bytes.Contains(night, []byte(`"external:warcraft-logs:2026-01-02"`)); got != score.WarcraftLogsReaderReady {
		t.Fatalf("night carries the warcraftlogs attribution=%v, release switch is %v", got, score.WarcraftLogsReaderReady)
	}
	if bytes.Contains(night, []byte(`"external:forever-logs:`)) {
		t.Fatal("a warcraftlogs cell was attributed to foreverlogs")
	}
	if score.WarcraftLogsReaderReady {
		return
	}
	none := c
	none.Forever = nil
	want, err := Analyze(context.Background(), bytes.NewReader(log), none)
	if err != nil || len(want) != 1 {
		t.Fatalf("runs=%d err=%v", len(want), err)
	}
	if !bytes.Equal(night, want[0].Night.Bytes) {
		t.Fatal("switch off: a warcraftlogs cell changed the worker night file")
	}
}
