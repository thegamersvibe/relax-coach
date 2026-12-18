package browse

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// COMPILED D21 (REVIEW-A10 finding 3, COMPILED-INPUTS N1): a healer whose
// officers switched off dry recovery and wasted mana keeps only the capacity
// signal, so the scorer marks his mana part not built and
// NightScore.ExcludedParts() names "mana". With the mana gate on, neither
// excludedParts array of a raid night (the night file's fight row and player
// row, and the browse pack's player) may list "mana": the site's reader and
// the pack writer close that vocabulary to the five base parts. The state
// stays visible as parts.mana: null.
func TestD21ManaNeverInExcludedParts(t *testing.T) {
	if !result.ManaReaderReady {
		t.Fatal("fixture: D10 switched the mana gate on")
	}
	n := r10Night(t)
	loaded, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	c := loaded.Snapshot() // a loaded Config reads its frozen snapshot
	c.Scoring.Healer.ManaOff = []string{"dry_recovery", "wasted_mana"}
	healer, healerName := n.Roster[0].ID, n.Roster[0].Name
	for i := range n.Fights {
		n.Fights[i].Roles[healer] = "healer"
	}
	n.Scores = score.Score(n.Fights, n.Deaths, nil, c)
	if err := score.Validate(n.Scores); err != nil {
		t.Fatal(err)
	}
	// Fixture: the scorer itself names mana as excluded for the healer.
	found := false
	for _, s := range n.Scores {
		if s.PlayerID == healer {
			found = slices.Contains(s.ExcludedParts(), "mana")
		}
	}
	if !found {
		t.Fatal("fixture: the healer's night does not exclude mana")
	}
	n.IncludeMana, n.IncludeCoverageDetail = true, true
	file, err := result.Encode(n)
	if err != nil {
		t.Fatalf("night file refused: %v", err)
	}
	if out := os.Getenv("D21_NIGHT_OUT"); out != "" {
		if err := os.WriteFile(out, file.Bytes, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var night struct {
		Players map[string]struct {
			Night struct {
				ExcludedParts []string
			}
			ExcludedParts []string
			Fights        map[string]struct {
				ExcludedParts []string
				Parts         map[string]json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(file.Bytes, &night); err != nil {
		t.Fatal(err)
	}
	// The healer's state stays visible on every one of his fights: the mana
	// key is present and literally null (COMPILED D21b).
	hp, ok := night.Players[healerName]
	if !ok || len(hp.Fights) != len(n.Fights) {
		t.Fatalf("night file: healer row %v with %d of %d fights", ok, len(hp.Fights), len(n.Fights))
	}
	for id, f := range hp.Fights {
		if m, ok := f.Parts["mana"]; !ok || string(m) != "null" {
			t.Errorf("night file: healer fight %s parts.mana present %v = %q, want null", id, ok, string(m))
		}
	}
	rows, fightRows := 0, 0
	for _, p := range night.Players {
		rows++
		if slices.Contains(p.ExcludedParts, "mana") || slices.Contains(p.Night.ExcludedParts, "mana") {
			t.Errorf("night file: mana in a player's excludedParts")
		}
		for _, f := range p.Fights {
			fightRows++
			if slices.Contains(f.ExcludedParts, "mana") {
				t.Errorf("night file: mana in a fight row's excludedParts")
			}
		}
	}
	if rows == 0 || fightRows == 0 {
		t.Fatalf("night file shape: %d players, %d fight rows", rows, fightRows)
	}
	for _, version := range []int{1, 2} {
		pack, err := Encode(Input{Config: activityConfig(t), IncludeCoverageDetail: true, Result: n, NightFile: file, Engine: "test", AdvancedLogging: true, DeathWindowMs: 10000, FormatVersion: version})
		if err != nil {
			t.Fatalf("pack format %d refused: %v", version, err)
		}
		var doc struct {
			Players []struct {
				Name          string
				ExcludedParts []string
			}
		}
		if err := json.Unmarshal(pack.Parts[0].JSON, &doc); err != nil {
			t.Fatal(err)
		}
		visited := false
		for _, p := range doc.Players {
			visited = visited || p.Name == healerName
			if slices.Contains(p.ExcludedParts, "mana") {
				t.Errorf("pack format %d: mana in excludedParts", version)
			}
		}
		if !visited {
			t.Errorf("pack format %d: no row for the healer", version)
		}
	}
}
