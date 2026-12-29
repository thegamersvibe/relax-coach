package fights

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Scoring 1.14.1: of the units the raid damaged, the one with the encounter's
// own name is the boss. On Sonya Darkhallow a Spirit of Vengeance has 1,428,900
// max health and she has 799,954: one stray hit on a Spirit made it the boss,
// and all damage to her was gone.
func TestNamesakeIsTheBoss(t *testing.T) {
	spirit := hostile(modeltest.Creature("Invented Spirit", 92))
	twin := hostile(modeltest.Creature(setUpBoss.Name, 93))
	oneHit := unitHits(spirit, 1428900)[:1]
	boss := unitHits(setUpBoss, 799954)
	index := func(p *Params) { p.DetailsFor = func(model.Fight) bool { return false } }
	for _, tc := range []struct {
		name string
		set  func(*Params)
		more []model.Event
		want []string
	}{
		{"one hit on a unit with more health", func(*Params) {}, append(slices.Clone(oneHit), boss...), []string{setUpBoss.ID}},
		{"the same without details", index, append(slices.Clone(oneHit), boss...), []string{setUpBoss.ID}},
		{"nobody hit the namesake", func(*Params) {}, oneHit, []string{spirit.ID}},
		{"two namesakes: more health", func(*Params) {}, append(unitHits(twin, 900000), boss...), []string{twin.ID}},
		{"listed boss units come first", func(p *Params) {
			p.BossUnits = func(int64) []CreatureSelector { return []CreatureSelector{{ID: 92}} }
		}, append(slices.Clone(oneHit), boss...), []string{spirit.ID}},
		{"a namesake that is a listed add", func(p *Params) {
			p.ListedAdds = func(int64) []CreatureSelector { return []CreatureSelector{{ID: 93}} }
		}, append(slices.Clone(oneHit), unitHits(twin, 5000)...), []string{spirit.ID}},
	} {
		// The candidates come from a map: a wrong comparison shows only in one
		// of their orders, so each case runs often enough to meet both.
		for range 20 {
			if f := unitPull(t, tc.set, tc.more...); !slices.Equal(f.BossUnits, tc.want) {
				t.Errorf("%s: boss units %v, want %v", tc.name, f.BossUnits, tc.want)
				break
			}
		}
	}
}
