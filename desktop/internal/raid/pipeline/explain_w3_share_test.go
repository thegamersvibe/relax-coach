package pipeline

import (
	"math/big"
	"strings"
	"testing"
)

// Next attributes a mechanics loss by the split the scorer used for that row.
// A W3 tank row (boss_avoided and boss_crit_crush present) is combined with
// tank_survival's mechanics weights (deaths 50, avoidable 30, avoided 10,
// crit+crush 10), not measure_weights.mechanics, which has no W3 keys: one
// Boiling Water hit is a cause of the loss, never all of it. Here avoidable
// loses 30 × 100, avoided 10 × 657 and crit+crush 10 × 230 tenths.
func TestExplainW3RowAttributesBySurvivalSplit(t *testing.T) {
	in := dpsInput(t)
	f := in.Fights["f1"]
	f.EncounterID = 3345
	in.Fights["f1"] = f
	in.Summary.Role = "tank"
	in.Night.Fights[0].Role = "tank"
	in.Night.Fights[0].Parts[2] = part("mechanics", 881, counts(
		"measured.deaths", 1, "points_tenths.deaths", 1000,
		"measured.avoidable", 1, "points_tenths.avoidable", 900, "avoidable_spell_1328846_hits", 1, "avoidable_spell_1328846_damage", 1000,
		"measured.boss_avoided", 1, "points_tenths.boss_avoided", 343,
		"measured.boss_crit_crush", 1, "points_tenths.boss_crit_crush", 770))
	in.Summary.Parts["mechanics"] = big.NewRat(8813, 100)
	in.Avoidable = map[string]AvoidHits{"Boiling Water": {Hits: 1, Damage: 1000}}
	_, next := explainShown(in)
	line := ""
	for _, l := range next {
		if strings.HasPrefix(l, "Move out of Boiling Water") {
			line = l
		}
	}
	if !strings.HasPrefix(line, "Move out of Boiling Water: 1 hit (a cause of the −") {
		t.Fatalf("Boiling Water fix %q in %q: want a share of the mechanics loss, not all of it", line, next)
	}
	share := causeShare(in, "mechanics", "avoidable")
	if want := big.NewRat(3000, 11870); share == nil || share.Cmp(want) != 0 {
		t.Fatalf("avoidable share %v, want %v", share, want)
	}
}
