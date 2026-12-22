package pipeline

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

// Death detail retains both deaths, including a tail event. The player's
// boss evidence omits dropped and uncounted pulls, not late wipe deaths.
func TestA09DeathScopes(t *testing.T) {
	c := testConfig(t)
	var all []DeathView
	fights := []model.Fight{{ID: "kill", Boss: true, Success: model.Some(1)}, {ID: "wipe", Boss: true, Success: model.Some(0)}, {ID: "unknown", Boss: true}, {ID: "trash"}, {ID: "dropped", Boss: true, Success: model.Some(0)}}
	for _, f := range fights {
		f.DurationMs = model.Some(60000)
		f.EndMs = 60000
		f.Name = "Trial"
		actor := model.Actor{ID: "p", Name: "Invented"}
		rows := DeathRows(f, []model.Death{{Player: actor, FightID: f.ID, TimeMs: 10000}, {Player: actor, FightID: f.ID, TimeMs: 60001, Cause: model.CauseAfterWipe}}, c)
		if len(rows) != 2 || rows[0].Time == rows[1].Time {
			t.Fatal(rows)
		}
		all = append(all, rows...)
	}
	for _, ko := range []bool{false, true} {
		c.Scoring.Night.KillsOnly = ko
		skip := playerEvidenceSkips(model.RunRaid, fights, []model.DroppedPull{{FightID: "dropped"}}, c)
		got := map[string]int{}
		for _, d := range countedDeaths(all, skip) {
			if d.Fight != "trash" {
				got[d.fightID]++
			}
		}
		for i, f := range fights {
			want := 0
			if i == 0 || !ko && i < 3 {
				want = 2
			}
			if got[f.ID] != want {
				t.Fatalf("ko %t id %s: %v", ko, f.ID, got)
			}
		}
	}
}
