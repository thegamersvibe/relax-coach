package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Exercise the real buildNight -> score/publish request, not a manually
// constructed report. The site credits verified membership, not chosen bytes.
func TestScorePublishSourceResults(t *testing.T) {
	full := syntheticLog(t, true, false)
	thin := syntheticLog(t, false, false)
	stray := syntheticLog(t, true, true) // another night despite the declared ID
	for _, tc := range []struct {
		name     string
		raws     [][]byte
		reverse  bool
		baseline bool
		statuses []string
	}{
		{name: "single", raws: [][]byte{full}, statuses: []string{"verified"}},
		{name: "unchosen_verified", raws: [][]byte{full, thin}, statuses: []string{"verified", "verified"}},
		{name: "stray", raws: [][]byte{full, stray}, statuses: []string{"verified", "dropped"}},
		{name: "stray_trigger_first", raws: [][]byte{full, stray}, reverse: true, statuses: []string{"dropped", "verified"}},
		{name: "baseline_and_stray", raws: [][]byte{full, stray}, baseline: true, statuses: []string{"verified", "dropped"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSite(t, tc.raws...)
			if tc.reverse {
				f.sources[0], f.sources[1] = f.sources[1], f.sources[0]
			}
			if tc.baseline {
				f.sources[0].Role = "baseline"
				f.sources[0].Coverage = []string{strings.Repeat("c", 64), strings.Repeat("d", 64)}
			}
			z := withScore(f, 1) // the first issued raw triggers the job, even when stray
			z.publishEnabled = true
			s, err := Run(context.Background(), scoreConfig(t, f, ScorePublish), io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			if len(z.publishBodies) != 1 || z.calls["finish"] != 1 || z.jobs[0].status != "done" || s.Score.Published != 1 {
				t.Fatalf("publish did not finish: calls=%v summary=%+v", z.calls, s.Score)
			}
			if !bytes.Equal(z.published, storedNight(t, full)) {
				t.Fatal("source reporting changed the published night")
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(z.publishBodies[0], &body); err != nil {
				t.Fatal(err)
			}
			raw, ok := body["sourceResults"]
			if !ok {
				t.Fatal("score/publish omitted sourceResults")
			}
			var got []map[string]string
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal("sourceResults is not an array of string-valued objects:", err)
			}
			want := make([]map[string]string, len(f.sources))
			for i, source := range f.sources {
				want[i] = map[string]string{"rawHash": source.Manifest.RawHash, "status": tc.statuses[i]}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("sourceResults must report every issued source in order, with only rawHash and status: got %v want %v", got, want)
			}
			// Optional cross-language proof: only request metadata and synthetic
			// source identities, never log/night contents or signed capabilities.
			if dir := os.Getenv("RAID_WORKER_SCORE_PUBLISH_FIXTURE_DIR"); dir != "" {
				issued := make([]map[string]any, len(f.sources))
				for i, source := range f.sources {
					issued[i] = map[string]any{"rawHash": source.Manifest.RawHash, "role": source.Role, "coverage": source.Coverage}
				}
				fixture, err := json.MarshalIndent(map[string]any{"request": json.RawMessage(z.publishBodies[0]), "issued": issued}, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, tc.name+".json"), fixture, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestScorePublishSourceResultsFailClosed(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{name: "raw_hash_mismatch", want: ErrMismatch},
		{name: "no_verified_sources", want: ErrMembership},
		{name: "dropped_baseline", want: ErrMembership},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, true, true))
			switch tc.name {
			case "raw_hash_mismatch":
				f.sources[1].Manifest.RawHash = strings.Repeat("e", 64)
				f.sources[1].Coverage = []string{f.sources[1].Manifest.RawHash}
			case "no_verified_sources":
				f.sources = f.sources[1:]
			case "dropped_baseline":
				f.sources[0], f.sources[1] = f.sources[1], f.sources[0]
				f.sources[0].Role = "baseline"
				f.sources[0].Coverage = []string{strings.Repeat("c", 64), strings.Repeat("d", 64)}
			}
			z := withScore(f, 1)
			z.publishEnabled = true
			s, err := Run(context.Background(), scoreConfig(t, f, ScorePublish), io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			if z.calls["publish"] != 0 || z.calls["finish"] != 0 || f.puts != 0 || len(z.publishBodies) != 0 {
				t.Fatalf("unverified night reached publish: calls=%v puts=%d", z.calls, f.puts)
			}
			if len(z.results) != 1 || z.results[0]["outcome"] != "failed" || z.results[0]["error"] != tc.want.Error() || s.Score.Failed != 1 {
				t.Fatalf("wrong refusal: results=%v summary=%+v", z.results, s.Score)
			}
		})
	}
}

func TestScoreShadowSourceResultsStayLocal(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, true, true))
	z := withScore(f, 1)
	z.publishEnabled = true
	s, err := Run(context.Background(), scoreConfig(t, f, ScoreShadow), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	// serveScore accepts only the unchanged result fields; sourceResults on
	// that route would be invalid_control rather than a settled shadow job.
	want := []map[string]any{{"jobId": z.jobs[0].id, "attempt": 1, "outcome": "done", "error": ""}}
	if !reflect.DeepEqual(z.results, want) || z.jobs[0].status != "done" || s.Score.Shadowed != 1 || len(s.Score.Jobs) != 1 || s.Score.Jobs[0].Code != "no_published_night" {
		t.Fatalf("shadow result changed: results=%v summary=%+v", z.results, s.Score)
	}
	if z.calls["publish"] != 0 || z.calls["finish"] != 0 || f.puts != 0 {
		t.Fatalf("shadow published source results: calls=%v puts=%d", z.calls, f.puts)
	}
}
