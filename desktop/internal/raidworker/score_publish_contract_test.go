package raidworker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// shapeDiff reports where got's JSON shape differs from the contract
// fixture's: the same object keys at every level, the same value kinds, and
// array elements shaped like the fixture's first element. Values are not
// compared; a null on either side matches any kind (a nullable field).
func shapeDiff(path string, want, got any) []string {
	if want == nil || got == nil {
		return nil
	}
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return []string{path + ": not an object"}
		}
		var out []string
		keys := map[string]bool{}
		for k := range w {
			keys[k] = true
		}
		for k := range g {
			keys[k] = true
		}
		names := make([]string, 0, len(keys))
		for k := range keys {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			wv, wok := w[k]
			gv, gok := g[k]
			switch {
			case !gok:
				out = append(out, path+"."+k+": missing")
			case !wok:
				out = append(out, path+"."+k+": not in the contract")
			default:
				out = append(out, shapeDiff(path+"."+k, wv, gv)...)
			}
		}
		return out
	case []any:
		g, ok := got.([]any)
		if !ok {
			return []string{path + ": not an array"}
		}
		if len(w) == 0 {
			return nil
		}
		var out []string
		for i, e := range g {
			out = append(out, shapeDiff(path+"[]", w[0], e)...)
			if len(out) > 0 {
				return append(out, fmt.Sprintf("%s[%d] is the first bad element", path, i))
			}
		}
		return nil
	case string:
		if _, ok := got.(string); !ok {
			return []string{path + ": not a string"}
		}
	case float64:
		if _, ok := got.(float64); !ok {
			return []string{path + ": not a number"}
		}
	case bool:
		if _, ok := got.(bool); !ok {
			return []string{path + ": not a boolean"}
		}
	}
	return nil
}

func readScoreFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "score-publish", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The score/publish request the worker sends has the contract fixture's
// shape (score-publish-request.json, the site's copy byte for byte), with
// sourceResults: one {rawHash, status} per issued source, and every status
// one the contract names (verified, dropped).
func TestScorePublishRequestMatchesContractFixture(t *testing.T) {
	var want map[string]any
	if err := json.Unmarshal(readScoreFixture(t, "score-publish-request.json"), &want); err != nil {
		t.Fatal(err)
	}
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, true, true))
	z := withScore(f, 1)
	z.publishEnabled = true
	if _, err := Run(context.Background(), scoreConfig(t, f, ScorePublish), io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(z.publishBodies) != 1 {
		t.Fatalf("publish calls %v", z.calls)
	}
	var got map[string]any
	if err := json.Unmarshal(z.publishBodies[0], &got); err != nil {
		t.Fatal(err)
	}
	if d := shapeDiff("request", want, got); len(d) != 0 {
		t.Fatalf("score/publish request differs from the contract fixture:\n%s", strings.Join(d, "\n"))
	}
	statuses := map[string]bool{}
	for _, r := range want["sourceResults"].([]any) {
		statuses[r.(map[string]any)["status"].(string)] = true
	}
	if !statuses["verified"] || !statuses["dropped"] || len(statuses) != 2 {
		t.Fatalf("contract fixture statuses %v", statuses)
	}
	results := got["sourceResults"].([]any)
	if len(results) != len(f.sources) {
		t.Fatalf("sourceResults %d entries for %d issued sources", len(results), len(f.sources))
	}
	for _, r := range results {
		if s, _ := r.(map[string]any)["status"].(string); !statuses[s] {
			t.Fatalf("status %q is not one the contract names", s)
		}
	}
}
