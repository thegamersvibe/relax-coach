package pipeline

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

// The fixture is produced by fixture.Write, never copied from a private log.
func TestNightExplainStoredEqualsLive(t *testing.T) {
	pages, err := ReadPages(bytes.NewReader(syntheticRaid(t)), nil, testConfig(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	checked, lines := 0, 0
	for _, p := range pages {
		if len(p.NightFile.Bytes) == 0 {
			continue
		}
		var file struct {
			Players map[string]struct{ Explain *struct{ Why, Next []string } }
		}
		if err := json.Unmarshal(p.NightFile.Bytes, &file); err != nil {
			t.Fatal(err)
		}
		rows := append(append(append([]PlayerView{}, p.Ranked...), p.Provisional...), p.Unscored...)
		for _, row := range rows {
			checked++
			stored, ok := file.Players[row.Name]
			if !ok {
				t.Fatal("missing player")
			}
			if len(row.Why)+len(row.Next) == 0 {
				if stored.Explain != nil {
					t.Error("empty explanation must be omitted")
				}
				continue
			}
			lines += len(row.Why) + len(row.Next)
			if stored.Explain == nil {
				t.Error("live EXPLAIN missing from night file")
				continue
			}
			if !slices.Equal(stored.Explain.Why, row.Why) || !slices.Equal(stored.Explain.Next, row.Next) {
				t.Error("stored lines differ from live EXPLAIN")
			}
		}
	}
	if checked == 0 {
		t.Fatalf("vacuous fixture: players=%d lines=%d", checked, lines)
	}
}
