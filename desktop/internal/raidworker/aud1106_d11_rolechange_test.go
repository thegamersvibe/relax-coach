package raidworker

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// d11RoleChangeLog is AST1106P's TestASTMixedSplit reproduction: barrowMeleeLog's
// 3489 kill, then the same pull five minutes later without the melee unit's
// swings and ending in a wipe. The warrior is graded tank on the kill and dps
// on the wipe, so the role vote ties and the night has no elected role.
func d11RoleChangeLog(t *testing.T) []byte {
	raw := barrowMeleeLog(t)
	lines := bytes.SplitAfter(raw, []byte("\n"))
	var out bytes.Buffer
	for _, line := range lines {
		if bytes.Contains(line, []byte("Synthetic Town")) {
			break
		}
		out.Write(line)
	}
	for _, line := range lines {
		if bytes.Contains(line, []byte("COMBAT_LOG_VERSION")) || bytes.Contains(line, []byte("ZONE_CHANGE")) || bytes.Contains(line, []byte("271308-00000002")) {
			continue
		}
		line = bytes.Replace(line, []byte("19:00:"), []byte("19:05:"), 1)
		line = bytes.Replace(line, []byte("19:01:"), []byte("19:06:"), 1)
		if bytes.Contains(line, []byte("ENCOUNTER_END")) {
			line = bytes.Replace(line, []byte(`,1,60000`), []byte(`,0,60000`), 1)
		}
		out.Write(line)
	}
	return out.Bytes()
}

// COMPILED D11b (ruling R2): on a normal night, a player graded in two roles
// with no elected night role has no night-wide Utility exclusion, while each
// fight keeps its own. This pins D11's general label change (score.go's
// setNightMetadata hook) so a golden regeneration cannot absorb it silently.
// Only the utility entry is asserted, so D21's mana change cannot collide.
func TestD11RoleChangeNightUtilityLabel(t *testing.T) {
	raw := d11RoleChangeLog(t)
	c := rules(t)
	if c.NightMode() != "" {
		t.Fatalf("night mode %q, want a normal night", c.NightMode())
	}
	app, err := pipeline.Build(bytes.NewReader(raw), nil, c, pipeline.Options{Engine: "test", PackFormats: []int{}})
	if err != nil || len(app) != 1 {
		t.Fatalf("app: %v count=%d", err, len(app))
	}
	wr, err := Analyze(t.Context(), bytes.NewReader(raw), c)
	if err != nil || len(wr) != 1 || !bytes.Equal(wr[0].Night.Bytes, app[0].File.Bytes) {
		t.Fatal("worker night differs from the app's")
	}
	if p := os.Getenv("D11B_NIGHT_OUT"); p != "" { // the site trace (RESULT-INT1106)
		if err := os.WriteFile(p, app[0].File.Bytes, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var doc struct {
		Players map[string]struct {
			Fights map[string]struct {
				Role          string   `json:"role"`
				ExcludedParts []string `json:"excludedParts"`
			} `json:"fights"`
			Night struct {
				Score    *float64 `json:"score"`
				Coverage *float64 `json:"coverage"`
				Rank     *int     `json:"rank"`
				Reason   string   `json:"unrankedReason"`
			} `json:"night"`
			ExcludedParts []string `json:"excludedParts"`
		} `json:"players"`
	}
	if err := json.Unmarshal(app[0].File.Bytes, &doc); err != nil {
		t.Fatal(err)
	}
	row, ok := doc.Players[barrowTank.Name]
	if !ok || len(row.Fights) != 2 {
		t.Fatalf("want the warrior on two pulls: %+v", row)
	}
	roles := map[string]bool{}
	for id, f := range row.Fights {
		roles[f.Role] = true
		if !slices.Contains(f.ExcludedParts, "utility") {
			t.Errorf("fight %s (%s) lost its own utility exclusion: %v", id, f.Role, f.ExcludedParts)
		}
	}
	if !roles["tank"] || !roles["dps"] {
		t.Fatalf("want one tank pull and one dps pull, got %v", roles)
	}
	if slices.Contains(row.ExcludedParts, "utility") {
		t.Errorf("no elected role, but the night row excludes utility: %v", row.ExcludedParts)
	}
	n := row.Night
	if n.Score == nil || *n.Score != 86.2 || n.Coverage == nil || *n.Coverage != 0.58 || n.Rank != nil || n.Reason != "role varies" {
		t.Errorf("night moved: score %v coverage %v rank %v reason %q", n.Score, n.Coverage, n.Rank, n.Reason)
	}
}
