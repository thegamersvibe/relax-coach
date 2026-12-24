package score_test

import (
	"fmt"
	"io/fs"
	"os"
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Drive Review, not a preconstructed verdict: both producers pass its output
// to the scorer. An exclusion must not transfer responsibility to healers.
// The carrier is the retired Reeking Miasma rule moved onto the listed spell
// 1328846, so the officer entries below can name it.
func TestA08ReviewAndScoreAgree(t *testing.T) {
	t.Parallel()
	for _, mech := range []struct {
		spell   int64
		carrier bool
	}{{1328846, false}, {listedGharalisSpell, true}} {
		spell := mech.spell
		rules := fs.FS(os.DirFS(rulesDir))
		if mech.carrier {
			rules = gharalisRules(t, gharalisCarrierOnListed)
		}
		for _, majority := range []bool{false, true} {
			if mech.carrier && majority {
				continue
			} // carrier owns a killing blow only
			f := fixture("dps", "dps", "healer", "tank")
			f.EncounterID = 3345
			victim, src := f.Players[0], model.Actor{ID: f.BossUnits[0]}
			owner := victim
			for _, p := range f.Players {
				f.Events = append(f.Events, maxHealth(p, 111000, 100000))
			}
			key := "avoidable_spell_1328846_hits"
			if mech.carrier {
				src, owner = f.Players[1], f.Players[1]
				key = "carrier_aura_1298627_hits"
				f.Events = append(f.Events, mt.At(112000).Dst(src).Spell(1298627, "Mark").Aura(model.AuraApplied, "DEBUFF").Build())
			}
			f.Events = append(f.Events, mt.At(116000).Src(src).Dst(victim).Spell(spell, "Pulse").Damage(40000, 0).Build())
			if majority {
				f.Events = append(f.Events, mt.At(116100).Src(src).Dst(victim).Spell(88, "Spark").Damage(5000, 0).Build())
			}
			f.Events = append(f.Events, mt.At(116200).Dst(victim).Died(0).Build())
			sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
			for _, tc := range []struct {
				label, section string
				charge         bool
			}{
				{"default", "", true},
				{"global", `{"enabled":false,"abilities":[],"progressBosses":[]}`, false},
				{"progress", `{"enabled":true,"abilities":[],"progressBosses":[3345]}`, false},
				{"other", `{"enabled":true,"abilities":[],"progressBosses":[3337]}`, true},
				{"disabled", fmt.Sprintf(`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":%d,"enabled":false}],"progressBosses":[]}`, spell), false},
				{"zero", fmt.Sprintf(`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":%d,"enabled":true,"weight":0}],"progressBosses":[]}`, spell), false},
				{"scaled", fmt.Sprintf(`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":%d,"enabled":true,"weight":0.25}],"progressBosses":[]}`, spell), true},
			} {
				t.Run(fmt.Sprintf("%d/carrier=%t/majority=%t/%s", spell, mech.carrier, majority, tc.label), func(t *testing.T) {
					c := hostedConfig(t, rules, tc.section)
					requireNoDroppedEntry(t, c)
					ds, _, _, err := death.Review(f, 160000, c)
					if err != nil || len(ds) != 1 {
						t.Fatalf("Review: %v %v", ds, err)
					}
					d := ds[0]
					if tc.charge {
						if d.Cause != model.CauseAvoidable || d.OwnerKind != model.OwnerPlayer || len(d.Owners) != 1 || d.Owners[0] != owner.Name {
							t.Errorf("wrong attribution: %+v", d)
						}
					} else if d.Cause == model.CauseAvoidable || len(d.Owners) > 0 || d.OwnerKind == model.OwnerPlayer || d.OwnerKind == model.OwnerHealers {
						t.Errorf("excused death: %s %s %v", d.Cause, d.OwnerKind, d.Owners)
					}
					p := part(t, playerScore(t, score.Score([]model.Fight{f}, ds, nil, c), owner), "mechanics")
					counts := p.Evidence.Counts
					if (counts[key] == 1) != tc.charge || (counts["owned_deaths"] == 1) != tc.charge {
						t.Errorf("hits=%d owned=%d want charge=%t", counts[key], counts["owned_deaths"], tc.charge)
					}
				})
			}
		}
	}
}
