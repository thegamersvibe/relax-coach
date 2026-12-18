package pipeline

import (
	"bytes"
	"encoding/json"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"slices"
	"strings"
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

func TestNightExplainCurrentEvidence(t *testing.T) {
	was := meleeCellsReady
	meleeCellsReady = true
	t.Cleanup(func() { meleeCellsReady = was })
	for _, swings := range []bool{false, true} {
		c := testConfig(t)
		// Complete outcomes only: the strict file cannot publish an unknown outcome.
		raw := bytes.ReplaceAll(killsOnlyPagesLog(t), []byte(",nil,59000"), []byte(",0,59000"))
		if swings {
			c = withCells(t, ExplainInput{}, map[int64][]string{3489: {"avoided", "crit_crush"}}).Config
			raw = streamSwingLog(t)
		} else {
			n := &c.Scoring.Night
			n.KillsOnly = true
			n.ProgressRule = "off"
			n.TrashShare, n.WipeWeight, n.FarmWipeWeight = 0, 0, 0
		}
		pages, err := ReadPages(bytes.NewReader(raw), nil, c, Options{})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, p := range pages {
			if len(p.NightFile.Bytes) == 0 {
				continue
			}
			var file struct {
				Players map[string]struct{ Explain struct{ Why, Next []string } }
			}
			if err := json.Unmarshal(p.NightFile.Bytes, &file); err != nil {
				t.Fatal(err)
			}
			for _, r := range append(append(slices.Clone(p.Ranked), p.Provisional...), p.Unscored...) {
				e := file.Players[r.Name].Explain
				if !slices.Equal(e.Why, r.Why) || !slices.Equal(e.Next, r.Next) {
					t.Errorf("swings=%v stored %q %q, shown %q %q", swings, e.Why, e.Next, r.Why, r.Next)
				}
				if swings {
					found = found || len(tankLines(e.Why)) > 0
				} else {
					found = found || strings.Contains(strings.Join(e.Next, " "), "Wild Slash: 2 hits")
				}
			}
		}
		if !found {
			t.Errorf("no stored evidence (swings=%v)", swings)
		}
	}
}

func TestNightExplainRaidCard(t *testing.T) {
	for _, role := range []string{"dps", "healer", "tank"} {
		in := dpsInput(t)
		in.Summary.Role = role
		in.Night.Fights[0].Role = role
		if role == "healer" {
			in = manaHealerInput(t)
		}
		if role == "tank" {
			in.Summary.Parts["output"] = rat(1000)
			in.Summary.Parts["activity"] = rat(1000)
		}
		why, next := raiderCard(nil, in)
		first := map[string]string{"dps": "Output 0.0/100", "healer": "Activity 40.0", "tank": "Mechanics 60.0/100"}[role]
		if len(why) == 0 || !strings.Contains(why[0], first) || len(next) > 3 {
			t.Errorf("%s: %q %q", role, why, next)
		}
		if role == "healer" && (!strings.Contains(strings.Join(why, " "), "41 s") || len(next) == 0 || !strings.Contains(next[0], "41 s")) {
			t.Error("missing measured recovery opportunity", why, next)
		}
	}
	in := manaHealerInput(t)
	in.Night.Fights[0].Parts = append(in.Night.Fights[0].Parts, model.Part{Name: "utility", NotBuilt: true, Evidence: model.Evidence{Counts: counts("utility_not_counted.lowered", 1)}})
	in.Summary.ExcludedParts = []string{"utility"}
	why, _ := raiderCard(nil, in)
	if !strings.Contains(strings.Join(why, " "), "would have lowered") {
		t.Error(why)
	}
	in.Summary.Role = ""
	in.Night.UnrankedReason = model.ReasonNoKills
	in.Config.Scoring.Night.KillsOnly = true
	why, next := raiderCard(nil, in)
	if len(why) != 1 || len(next) != 0 || !strings.Contains(why[0], "0 boss kills") {
		t.Error(why, next)
	}
}

func TestNightExplainRosterPrivacy(t *testing.T) {
	roster := []model.Actor{{ID: "p", Name: "InventedSolo-PvP-EU"}, {ID: "q", Name: "Zêphyrus-Oak-PvP-EU"}}
	for _, form := range []string{"Zêphyrus-Oak", "Zêphyrus-Oak-PvP-EU", "ZÊPHYRUS-Oak's", "Zêphyrus", "Zêphyrus-Oak’s", "zêph\u200byrus-Oak"} {
		in := manaHealerInput(t)
		in.Night.Fights[0].Parts = append(in.Night.Fights[0].Parts, model.Part{Name: "utility", Evidence: model.Evidence{Text: form + " turned off by officers."}})
		why, next := raiderCard(roster, in)
		if len(why) == 0 {
			t.Fatal("vacuous card")
		}
		for _, line := range append(why, next...) {
			if strings.Contains(line, form) {
				t.Error("roster text in card", line)
			}
		}
	}
}
