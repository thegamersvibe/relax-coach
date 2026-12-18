package score_test

// REVIEW-A01 REQUIRED-1 (COMPILED D16), the reviewer's red test. A buff line
// seen after a run has ended and before the next run's zone line belongs to
// the next run. Uses the helpers of aud1106_a01_carry_test.go and
// used_test.go.

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

func TestA01CarryAcrossRuns(t *testing.T) {
	c := usedConfig(t, usedRules())
	p := fixture("dps").Players[0]
	boss := mt.Creature("Practice Tower", 42)
	zone := func(at, inst, diff int64) model.Event {
		return model.Event{Kind: model.ZoneChange, TimeMs: at, Zone: &model.Zone{InstanceID: inst, Difficulty: diff, Name: fmt.Sprint("zone ", inst)}}
	}
	pullAt := func(at, inst int64) []model.Event {
		start, end := mt.Encounter(model.Encounter{ID: 7, Name: boss.Name, Difficulty: 1, GroupSize: 10, InstanceID: model.Some(inst), Success: model.Some(1), FightMs: model.Some(60000)}, at, at+60000)
		ci := pull(p.ID, "7101", 99)
		return []model.Event{start, {Kind: model.CombatantInfo, TimeMs: at, Info: &ci},
			mt.At(at+10000).Src(p).Dst(boss).Damage(6000, -1).Build(), {Kind: model.CastSuccess, TimeMs: at + 10000, Src: p}, end}
	}
	flask := func(at int64) model.Event { return a01Buff(p, model.AuraApplied, at, auraFlask) }
	gone := func(at int64) model.Event { return a01Buff(p, model.AuraRemoved, at, auraFlask) }
	const gap = 1800000 // the default re-entry gap
	first := [][]model.Event{{zone(90000, 99, 1), flask(99000)}, pullAt(100000, 99)}
	for _, tc := range []struct {
		name string
		runs int
		want int64 // carried on the last pull
		rest [][]model.Event
	}{
		{"same raid, back inside the gap", 1, 1, [][]model.Event{{zone(200000, 1, 0), flask(290000), zone(290200, 99, 1)}, pullAt(300000, 99)}},
		{"other raid, buff line before its zone line", 2, 1, [][]model.Event{{zone(200000, 1, 0), flask(290000), zone(290200, 77, 1)}, pullAt(300000, 77)}},
		{"same raid after the gap, buff line before its zone line", 2, 1, [][]model.Event{{zone(200000, 1, 0), flask(200000 + gap + 99000), zone(200000+gap+99900, 99, 1)}, pullAt(200000+gap+100000, 99)}},
		{"removed outside, drunk again outside", 2, 1, [][]model.Event{{zone(200000, 1, 0), gone(250000), flask(290000), zone(290200, 77, 1)}, pullAt(300000, 77)}},
		{"other raid, no line after leaving", 2, 0, [][]model.Event{{zone(200000, 1, 0), zone(290200, 77, 1)}, pullAt(300000, 77)}},
		{"removed outside between two raids", 2, 0, [][]model.Event{{zone(200000, 1, 0), flask(250000), gone(280000), zone(290200, 77, 1)}, pullAt(300000, 77)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var events []model.Event
			for _, part := range append(append([][]model.Event{}, first...), tc.rest...) {
				events = append(events, part...)
			}
			params := pipeline.FightParams(c)
			params.DetailsFor = func(model.Fight) bool { return true }
			r, err := fights.Build(events, params)
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Runs) != tc.runs {
				t.Fatalf("runs = %d, want %d", len(r.Runs), tc.runs)
			}
			var last *model.Fight
			for i := range r.Runs {
				for j := range r.Runs[i].Fights {
					if r.Runs[i].Fights[j].Boss {
						last = &r.Runs[i].Fights[j]
					}
				}
			}
			if last == nil {
				t.Fatal("no boss pull")
			}
			f := *last
			f.Roles = map[string]string{p.ID: "tank"}
			counts := usedCounts(t, c, f)
			if got := int64(len(f.PrepAuras[p.ID])); got != tc.want {
				t.Errorf("carried = %d, want %d", got, tc.want)
			}
			if counts["prep_items_met"] != tc.want || counts["prep_missing.flask"] != 1-tc.want {
				t.Errorf("met = %d, missing flask = %d, want %d and %d", counts["prep_items_met"], counts["prep_missing.flask"], tc.want, 1-tc.want)
			}
		})
	}
}
