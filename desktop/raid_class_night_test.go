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
		name, second, prep, cast, want string
		firstBoss                      bool
		disagreements                  int
	}{
		{"talents_first_only_over_prep", "", "MAGE", "", "WARRIOR", true, 1},
		{"talents_both_over_prep", "WARRIOR", "MAGE", "", "WARRIOR", true, 2},
		{"talents_over_contrary_cast", "", "", "MAGE", "WARRIOR", true, 1},
		{"peer_talents_disagree", "MAGE", "", "", "", true, 1},
		{"boss_talents_over_pull", "MAGE", "", "", "MAGE", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := identityConfig(t)
			r := raidPageFixture()
			a := r.Fights[0].Players[0]
			second := r.Fights[0]
			second.ID += "-second"
			second.StartMs += 100000
			second.EndMs += 100000
			second.Combatants = []model.Combatant{{PlayerID: a.ID, Talents: classTalent(c, tc.second)}}
			r.Fights[0].Boss = tc.firstBoss
			r.Fights[0].Combatants = []model.Combatant{{PlayerID: a.ID, Talents: classTalent(c, "WARRIOR")}}
			r.Fights = append(r.Fights, second)
			r.EndMs = second.EndMs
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
			got := ""
			if v := doc.Players[a.Name].Class; v != nil {
				got = *v
			}
			if got != tc.want {
				t.Fatalf("night class=%q want=%q", got, tc.want)
			}
		})
	}
}
