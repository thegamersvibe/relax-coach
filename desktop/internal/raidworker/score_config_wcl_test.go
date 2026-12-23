package raidworker

import (
	"bytes"
	"encoding/json"
	"testing"
)

// wclBaselineBody is the frozen score_config baseline body as a Warcraft Logs
// file: the Warcraft Logs attribution pair, the all-enemies damage mode and
// every boss on warcraftlogs.
func wclBaselineBody(t *testing.T) []byte {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(fixtureBytes(t, "baseline-body.json"), &v); err != nil {
		t.Fatal(err)
	}
	src := v["source"].(map[string]any)
	src["name"], src["url"] = "Warcraft Logs", "https://forever.warcraftlogs.com/"
	src["filters"].(map[string]any)["damageMode"] = "all-enemies"
	for _, b := range v["bosses"].([]any) {
		b.(map[string]any)["source"] = "warcraftlogs"
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The worker's score_config path loads a hosted Warcraft Logs file through
// the app's own loader: the note names it hosted (never refused or role), and
// the night is the app's night under the same file, attributed
// external:warcraft-logs:<date> and never external:forever-logs.
func TestScoreConfigWarcraftLogsBaseline(t *testing.T) {
	body := wclBaselineBody(t)
	sc := fixtureConfig(t)
	sc.baseline = &siteDoc{"2026-01-02.1", body}
	f, c := scoreConfigSite(t, sc)
	s := runMerged(t, f, c)
	wantNote(t, s, ScoreConfig{Rules: "hosted:7", Baseline: "hosted:2026-01-02.1"})
	got := f.workerNight(t)
	if !bytes.Contains(got, []byte(`"external:warcraft-logs:2026-01-02"`)) || bytes.Contains(got, []byte(`external:forever-logs`)) {
		t.Fatalf("worker night attribution:\n%.600s", got)
	}
	if want := appNight(t, f.uploadedRaw(t), appConfig(t, sc.rules.body, body)); !bytes.Equal(got, want) {
		t.Fatalf("worker night differs from the app's night under the Warcraft Logs file:\nworker %.600s\napp    %.600s", got, want)
	}
}
