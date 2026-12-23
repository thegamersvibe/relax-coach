package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// shareEraBody is a Warcraft Logs row with made-up share cells for the
// fixture night's holy priest.
func shareEraBody(t *testing.T, version string) []byte {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(eraBody(t, version, true), &v); err != nil {
		t.Fatal(err)
	}
	for _, metric := range []string{"activity", "activity_need"} {
		v["cells"] = append(v["cells"].([]any), map[string]any{"bossId": 42, "metric": metric, "class": "PRIEST", "spec": "Holy", "profile": "PRIEST.holy", "median": 0.4, "p75": 0.5, "p90": 0.6, "entries": 21, "pooled": true})
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A night the table gives a file with share cells is judged against them in
// the worker and in the page builder, same bytes; the night before, whose
// file has none, is as it was. The part keeps a label every site reads.
func TestEraSpecActivityNight(t *testing.T) {
	rows := eraRows(t)
	before := eraConfig(t, rows)
	rows[2].body = shareEraBody(t, "2026-02-11.1")
	c := eraConfig(t, rows)
	one := workerAbsorbLog(t, c, 0)
	raw := append(append([]byte{}, one...), shiftedLog(t, one, 24*time.Hour)...)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), c)
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs=%d err=%v", len(runs), err)
	}
	nights, err := pipeline.Build(bytes.NewReader(raw), nil, c, pipeline.Options{Engine: Version, PackFormats: []int{2}})
	if err != nil || len(nights) != 2 {
		t.Fatalf("nights=%d err=%v", len(nights), err)
	}
	for i, want := range []int{0, 1} {
		if !bytes.Equal(runs[i].Night.Bytes, nights[i].File.Bytes) {
			t.Fatalf("night %d: the worker and the page builder differ", i)
		}
		if got := bytes.Count(runs[i].Night.Bytes, []byte(`"spec_active_entries":21`)); got != want {
			t.Fatalf("night %d: %d parts judged by spec, want %d: %.3000s", i, got, want, runs[i].Night.Bytes)
		}
	}
	old, err := Analyze(context.Background(), bytes.NewReader(raw), before)
	if err != nil || len(old) != 2 {
		t.Fatalf("runs=%d err=%v", len(old), err)
	}
	parts := func(night []byte) []any {
		var v any
		if err := json.Unmarshal(night, &v); err != nil {
			t.Fatal(err)
		}
		var found []any
		var walk func(any)
		walk = func(v any) {
			switch v := v.(type) {
			case map[string]any:
				if a, ok := v["activity"].(map[string]any); ok && a["evidence"] != nil {
					found = append(found, a)
				}
				for _, x := range v {
					walk(x)
				}
			case []any:
				for _, x := range v {
					walk(x)
				}
			}
		}
		walk(v)
		return found
	}
	judged := 0
	for _, p := range parts(runs[1].Night.Bytes) {
		a := p.(map[string]any)
		n := a["evidence"].(map[string]any)["counts"].(map[string]any)
		if n["spec_active_entries"] == nil {
			continue
		}
		judged++
		if a["baseline"] != "role" || a["baselineEntries"] != nil || a["score"] == nil || n["spec_active_pooled"] != 1.0 || n["spec_active_top_ppm"] != 600000.0 {
			t.Fatalf("activity part %v", a)
		}
	}
	for i, want := range []string{"against our own raid", "against public players of your spec over all bosses"} {
		stored := strings.ToLower(strings.Join(storedWhy(t, runs[i].Night.Bytes), "\n"))
		stored = strings.ReplaceAll(stored, "% for ", " ") // the healer line puts the number between
		if !strings.Contains(regexp.MustCompile(`against [0-9.]+ `).ReplaceAllString(stored, "against "), want) {
			t.Errorf("night %d: stored why does not say %q: %q", i, want, stored)
		}
	}
	if judged != 1 || bytes.Contains(old[1].Night.Bytes, []byte("spec_active_")) {
		t.Fatalf("judged %d", judged)
	}
}

// storedWhy is every activity line of explain.why in a night file.
func storedWhy(t *testing.T, night []byte) []string {
	t.Helper()
	var v any
	if err := json.Unmarshal(night, &v); err != nil {
		t.Fatal(err)
	}
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if e, ok := v["explain"].(map[string]any); ok {
				for _, l := range e["why"].([]any) {
					if strings.Contains(l.(string), "Activity ") {
						out = append(out, l.(string))
					}
				}
			}
			for _, x := range v {
				walk(x)
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(v)
	return out
}
