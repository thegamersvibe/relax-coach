package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func releaseFlagsJSON(t *testing.T, label string, b []byte) map[string]any {
	t.Helper()
	var v map[string]any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	return v
}

func releaseFlagsGunzip(t *testing.T, label string, b []byte) map[string]any {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	return releaseFlagsJSON(t, label, raw)
}

func releaseFlagsHasUtility(v any) bool {
	list, _ := v.([]any)
	return slices.Contains(list, any("utility"))
}

// What 1.9.4 ships: the identity fields (browse specs, fight spec, output
// baseline and its entry count) and the coverage detail (excluded parts) reach
// the night file and both pack versions through the real officer page path
// (readRaidPagesSelected with packs on, as raid_opening.go and the pack
// recovery call it). The test never sets a reader flag itself; it reads what
// production writes, so turning either production switch off fails it.
func TestRaidReleaseOutputCarriesSpecsAndCoverageDetail(t *testing.T) {
	c := absorbSwitchConfig(t)
	pages, err := readRaidPagesSelected(bytes.NewReader(absorbSwitchLog(t, c, 0)), nil, c, "", -1, true)
	if err != nil || len(pages) != 1 {
		t.Fatalf("pages=%d err=%v", len(pages), err)
	}
	p := pages[0]
	if len(p.BrowsePacks) != 2 || p.BrowseError != "" {
		t.Fatalf("packs=%d error=%q", len(p.BrowsePacks), p.BrowseError)
	}
	const healer, external = "AbsorbswitchA-Example", "external:forever-logs:2026-01-02"

	// Night file: coverage detail on the player and each fight row, and the
	// baseline entry count on the external output comparison.
	night := releaseFlagsJSON(t, "night", p.NightFile.Bytes)
	player, _ := night["players"].(map[string]any)[healer].(map[string]any)
	if player == nil {
		t.Fatalf("night has no %s", healer)
	}
	if !releaseFlagsHasUtility(player["excludedParts"]) {
		t.Fatalf("night player lacks excludedParts utility: %v", player["excludedParts"])
	}
	rows, _ := player["fights"].(map[string]any)
	if len(rows) != 1 {
		t.Fatalf("night fight rows: %v", rows)
	}
	var fightID, spec string
	var entries json.Number
	for id, v := range rows {
		row := v.(map[string]any)
		fightID = id
		spec, _ = row["specId"].(string)
		if !releaseFlagsHasUtility(row["excludedParts"]) {
			t.Fatalf("night fight row lacks excludedParts utility: %v", row)
		}
		output, _ := row["parts"].(map[string]any)["output"].(map[string]any)
		entries, _ = output["baselineEntries"].(json.Number)
		if output["baseline"] != external || entries == "" {
			t.Fatalf("night output part lacks the external baseline count: %v", output)
		}
	}
	if spec == "" {
		t.Fatal("fixture guard: the healer has no spec in the night file")
	}

	seen := map[int]bool{}
	for _, pack := range p.BrowsePacks {
		var m struct{ FormatVersion int }
		if err := json.Unmarshal(pack.Manifest, &m); err != nil {
			t.Fatal(err)
		}
		seen[m.FormatVersion] = true
		var browse, fight map[string]any
		for _, part := range pack.Parts {
			switch {
			case strings.HasSuffix(part.Path, "browse.json.gz"):
				browse = releaseFlagsGunzip(t, part.Path, part.Gzip)
			case strings.HasSuffix(part.Path, "fight-"+fightID+".json.gz"):
				fight = releaseFlagsGunzip(t, part.Path, part.Gzip)
			}
		}
		if browse == nil || fight == nil {
			t.Fatalf("format %d: browse or fight part missing", m.FormatVersion)
		}
		index := -1
		for i, v := range browse["players"].([]any) {
			row := v.(map[string]any)
			if row["name"] == healer {
				index = i
			}
			// Coverage detail rides both pack versions.
			if !releaseFlagsHasUtility(row["excludedParts"]) {
				t.Fatalf("format %d: browse player %v lacks excludedParts utility", m.FormatVersion, row["name"])
			}
			_, hasSpecs := row["specs"]
			if hasSpecs != (m.FormatVersion == 2) {
				t.Fatalf("format %d: browse player %v specs present=%v", m.FormatVersion, row["name"], hasSpecs)
			}
		}
		if index < 0 {
			t.Fatalf("format %d: browse has no %s", m.FormatVersion, healer)
		}
		if m.FormatVersion != 2 {
			continue
		}
		if got := browse["players"].([]any)[index].(map[string]any)["specs"]; !slices.Equal(got.([]any), []any{spec}) {
			t.Fatalf("browse specs=%v want [%s]", got, spec)
		}
		found := false
		for _, v := range fight["players"].([]any) {
			row := v.(map[string]any)
			if _, ok := row["spec"]; !ok {
				t.Fatalf("fight player row lacks spec: %v", row)
			}
			if n, ok := row["player"].(json.Number); !ok || n.String() != strconv.Itoa(index) {
				continue
			}
			found = true
			if row["spec"] != spec || row["outputBaseline"] != external || row["baselineEntries"] != entries {
				t.Fatalf("fight row spec=%v outputBaseline=%v baselineEntries=%v, want %s %s %s", row["spec"], row["outputBaseline"], row["baselineEntries"], spec, external, entries)
			}
		}
		if !found {
			t.Fatal("fight slice has no healer row")
		}
	}
	if !seen[1] || !seen[2] {
		t.Fatalf("pack versions %v", seen)
	}
}
