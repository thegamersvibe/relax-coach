package score_test

import (
	"math/big"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// #187: on a coreless night (no fight of the role measured its core part)
// every fight counts, and the farm-wipe cap is taken over all of the role's
// boss fights, not over the core-measured ones (there are none). The score,
// the night table and NightContributing apply the same cap factor.
func TestCorelessNightFarmCap(t *testing.T) {
	c := config(t)
	// utility has no measure, so a dps whose core part is utility measures
	// it in no fight: every night is coreless.
	c.Scoring.CoreParts["dps"] = []string{"utility"}
	k, w1, w2, w3 := e3Kill(0, "b"), e3Wipe(200000, "c"), e3Wipe(400000, "d"), e3Wipe(600000, "e")
	fights := []model.Fight{k, w1, w2, w3}
	ns := e3Night(t, c, fights...)
	if ns.UnrankedReason != model.CorePartReason("utility") {
		t.Fatalf("fixture night is not coreless: reason %q", ns.UnrankedReason)
	}
	for _, fs := range ns.Fights {
		if fs.UnrankedReason == "" {
			t.Fatalf("fixture fight %s kept its core part", fs.FightID[:1])
		}
	}
	// 3 × 0.25 = 0.75 > 0.25 (20 % of the night): each farm wipe scales to
	// 1/12, as on a night with the core part measured
	// (TestE3FarmWipesAreCappedTogether).
	want := map[string]*big.Rat{k.ID: r(1, 1), w1.ID: r(1, 12), w2.ID: r(1, 12), w3.ID: r(1, 12)}
	e3Check(t, ns, want)
	weights, capped := score.NightContributing(model.RunRaid, fights, ns, "dps", c)
	if !capped || len(weights) != len(want) {
		t.Fatalf("contributing %d fights, capped %v", len(weights), capped)
	}
	for id, w := range want {
		if weights[id] == nil || weights[id].Cmp(w) != 0 {
			t.Fatalf("contributing %s weight %v, want %v", id[:1], weights[id], w)
		}
	}
	// The night table weighs each part's rows the same way: output has a
	// row in every fight.
	sum, err := score.NightRoleParts(model.RunRaid, fights, ns, c)
	if err != nil {
		t.Fatal(err)
	}
	num, den := new(big.Rat), new(big.Rat)
	for _, fs := range ns.Fights {
		for _, p := range fs.Parts {
			if p.Name == "output" && p.Tenths.Present {
				num.Add(num, new(big.Rat).Mul(want[fs.FightID], big.NewRat(p.Tenths.V, 10)))
				den.Add(den, want[fs.FightID])
			}
		}
	}
	if den.Sign() == 0 || sum.Parts["output"] == nil || sum.Parts["output"].Cmp(new(big.Rat).Quo(num, den)) != 0 {
		t.Fatalf("night table output %v, want %v", sum.Parts["output"], new(big.Rat).Quo(num, den))
	}
}
