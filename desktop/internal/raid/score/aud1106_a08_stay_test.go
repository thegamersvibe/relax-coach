package score_test

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"sort"
	"testing"
)

func TestA08SeparateStays(t *testing.T) {
	t.Parallel()
	for _, kind := range []model.Kind{model.AuraRemoved, model.AuraApplied, model.AuraRefresh} {
		for _, off := range []bool{false, true} {
			f := fixture("healer", "healer", "dps")
			f.InstanceID, f.EncounterID = 2981, 3345
			p, boss := f.Players[0], mt.Creature("Training Rain", 42)
			const id = 1263738
			hit := func(ms int64) model.Event {
				return mt.At(ms).Src(boss).Dst(p).Spell(id, "Pool").Damage(1000, 0).Build()
			}
			f.Events = append(f.Events, maxHealth(p, 111000, 10000), hit(112000), mt.At(112500).Src(boss).Dst(p).Spell(id, "Pool").Aura(kind, "DEBUFF").Build(), hit(113000), mt.At(113100).Src(p).Dst(p).Heal(2000, 0).Build(), mt.At(113200).Dst(p).Died(0).Build())
			sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
			section := ""
			if off {
				section = `{"enabled":false,"abilities":[],"progressBosses":[]}`
			}
			// The pool stay rule is the retired 3345 entry's (no officer entry names it).
			c := gharalisOfficerConfig(t, retiredGharalis, section)
			rule, _ := c.Encounter(3345)
			want := kind == model.AuraRefresh
			if a := cfg.AvoidableHits(f.Events, rule.Mechanics[0], nil); (len(a) == 1) != want || len(a) > 1 {
				t.Errorf("%v: admission=%v", kind, a)
			}
			ds, _, _, err := death.Review(f, 160000, c)
			if err != nil || len(ds) != 1 || (ds[0].Cause == model.CauseAvoidable) != (want && !off) {
				t.Errorf("%v off=%v death=%v err=%v", kind, off, ds, err)
			}
			row := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), p)
			counts := part(t, row, "mechanics").Evidence.Counts
			if (counts["avoidable_spell_1263738_hits"] == 1) != (want && !off) || (counts["officer_avoidable_hits.1263738"] == 1) != (want && off) {
				t.Errorf("%v off=%v counts=%v", kind, off, counts)
			}
			debt := int64(2000)
			if want {
				debt = 1000
			}
			if got := part(t, row, "output").Evidence.Counts["answered_effective"]; got != debt {
				t.Errorf("%v off=%v answered=%d want %d", kind, off, got, debt)
			}
		}
	}
}
