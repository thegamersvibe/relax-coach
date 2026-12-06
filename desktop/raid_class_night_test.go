package main

import (
	"encoding/json"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func classTalent(c cfg.Config, class string) [][3]int64 {
	for _, tree := range c.TalentNodes.Trees {
		if tree.Class == class {
			return [][3]int64{{tree.Tabs[0].Nodes[0], 1, 1}}
		}
	}
	return nil
}

func TestRaidNightClassEvidenceOrder(t *testing.T) {
	for _, tc := range []struct {
		name, first, second, prep, cast, want string
		firstBoss                             bool
		disagreements                         int
	}{
		{"talents_first_only_over_prep", "WARRIOR", "", "MAGE", "", "WARRIOR", true, 1},
		{"talents_both_over_prep", "WARRIOR", "WARRIOR", "MAGE", "", "WARRIOR", true, 2},
		{"talents_over_contrary_cast", "WARRIOR", "", "", "MAGE", "WARRIOR", true, 1},
		{"peer_talents_disagree", "WARRIOR", "MAGE", "", "", "", true, 1},
		{"pull_warrior_boss_mage_talents_unknown", "WARRIOR", "MAGE", "", "", "", false, 1},
		{"pull_mage_boss_warrior_talents_unknown", "MAGE", "WARRIOR", "", "", "", false, 1},
		{"pull_talents_only_over_prep", "WARRIOR", "", "MAGE", "", "WARRIOR", false, 1},
		{"pull_talents_only_over_cast", "WARRIOR", "", "", "MAGE", "WARRIOR", false, 1},
		{"prep_over_cast", "", "", "MAGE", "ROGUE", "MAGE", false, 2},
	} {
		for _, order := range []string{"forward", "reverse"} {
			t.Run(tc.name+"/"+order, func(t *testing.T) {
				c := identityConfig(t)
				r := raidPageFixture()
				a := r.Fights[0].Players[0]
				second := r.Fights[0]
				second.ID += "-second"
				second.StartMs += 100000
				second.EndMs += 100000
				second.Combatants = []model.Combatant{{PlayerID: a.ID, Talents: classTalent(c, tc.second)}}
				r.Fights[0].Boss = tc.firstBoss
				r.Fights[0].Combatants = []model.Combatant{{PlayerID: a.ID, Talents: classTalent(c, tc.first)}}
				r.Fights = append(r.Fights, second)
				r.EndMs = second.EndMs
				if order == "reverse" {
					r.Fights[0], r.Fights[1] = r.Fights[1], r.Fights[0]
					// Publication sorts by start time; reverse chronology too.
					r.Fights[0].StartMs, r.Fights[1].StartMs = r.Fights[1].StartMs, r.Fights[0].StartMs
					r.Fights[0].EndMs, r.Fights[1].EndMs = r.Fights[1].EndMs, r.Fights[0].EndMs
				}
				if tc.cast != "" {
					r.ClassCasts = map[string][]string{a.ID: {tc.cast}}
				}
				save := []byte(`RelaxRaidDB={version=1,prep={version=1}}`)
				if tc.prep != "" {
					save = raidPrepStore([]int64{r.StartMs / 1000}, []string{a.Name})
				}
				page, err := buildRaidPage(r, logfmt.ParseReport{}, save, c)
				if err != nil {
					t.Fatal(err)
				}
				if page.ClassDisagreements != tc.disagreements {
					t.Fatalf("disagreements=%d want=%d", page.ClassDisagreements, tc.disagreements)
				}
				var doc struct {
					Players map[string]struct{ Class *string }
				}
				if err := json.Unmarshal(page.NightFile.Bytes, &doc); err != nil {
					t.Fatalf("publication: %v %s", err, page.NightFileError)
				}
				player, ok := doc.Players[a.Name]
				if !ok {
					t.Fatal("participant missing from night publication")
				}
				got := ""
				if v := player.Class; v != nil {
					got = *v
				}
				if got != tc.want || tc.want == "" && player.Class != nil {
					t.Fatalf("night class=%q want=%q (unknown must be null)", got, tc.want)
				}
			})
		}
	}
}
