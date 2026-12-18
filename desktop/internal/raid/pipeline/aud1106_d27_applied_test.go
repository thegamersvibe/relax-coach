package pipeline

import (
	"math/big"
	"regexp"
	"strconv"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// d27Input is a dps night with a boss kill and a trash pull. Preparation is
// measured on the boss pull only (0/100); the trash pull is perfect and has no
// Preparation. The night average says Preparation 0/100, but it only cost
// points on the boss pull, so its applied loss is far below the nominal
// (100-0)*weight/total estimate.
func d27Input(t *testing.T) ExplainInput {
	in := dpsInput(t)
	in.Night.Fights[0].Parts[4] = part("preparation", 0, counts("potion_count", 0, "food_count", 0, "measured.stock", 1, "points_tenths.stock", 0))
	in.Summary.Parts["preparation"] = rat(0)
	tf := explainFight("t1", true)
	tf.Boss = false
	tf.EncounterID = 0
	tf.Name = "Trash"
	in.Fights["t1"] = tf
	in.Night.Fights = append(in.Night.Fights, model.FightScore{FightID: "t1", PlayerID: "p", Role: "dps", Tenths: model.Some(1000), Coverage: 90, Parts: []model.Part{
		part("output", 1000, counts("boss_damage", 6000, "fight_ms", 60000, "alive_ms", 60000, "measured.boss_damage", 1, "points_tenths.boss_damage", 1000)),
		part("activity", 1000, counts("active_ms", 60000, "fight_ms", 60000, "alive_ms", 60000, "measured.active_time", 1, "points_tenths.active_time", 1000)),
		part("mechanics", 1000, counts("measured.deaths", 1, "points_tenths.deaths", 1000)),
		{Name: "utility", NotBuilt: true},
		{Name: "preparation"},
	}})
	in.Night.Tenths = model.Some(700)
	return in
}

// perfectNight makes the published night and its pulls agree with a summary
// whose every part is 100 (COMPILED D27). Before D27 a dps explanation read
// only the summary, so fixtures that set the summary alone stayed coherent;
// the applied attribution reads the published night tenths and the pulls.
func perfectNight(in *ExplainInput) {
	in.Night.Tenths = model.Some(1000)
	for i := range in.Night.Fights {
		fs := &in.Night.Fights[i]
		fs.Tenths = model.Some(1000)
		fs.Parts = append([]model.Part(nil), fs.Parts...)
		for j := range fs.Parts {
			if fs.Parts[j].Tenths.Present {
				fs.Parts[j].Tenths = model.Some(1000)
			}
		}
	}
}

var (
	d27Why  = regexp.MustCompile(`^(?:Pull [0-9]+: )?([A-Z][a-z]+) [0-9.]+/100 \(−([0-9]+\.[0-9]) weighted points\)`)
	d27Next = regexp.MustCompile(`−([0-9]+\.[0-9]) points on ([A-Z][a-z]+)`)
)

// COMPILED D27 (REVIEW-A05 F2): the card's loss figures use the applied
// weights for every role, not only on nights with healer pulls.
func TestD27DpsCardUsesAppliedLosses(t *testing.T) {
	in := d27Input(t)
	want := "applied"
	if applied := healerLosses(in); applied == nil {
		t.Error("no applied attribution for a dps night with published tenths")
	} else {
		want = applied["preparation"].FloatString(1)
	}
	weights := roleWeights("dps", in.Config)
	total := 0.0
	for name, w := range weights {
		if in.Summary.Parts[name] != nil {
			total += w
		}
	}
	nominal := strconv.FormatFloat(100*weights["preparation"]/total, 'f', 1, 64)
	if want == nominal {
		t.Fatalf("fixture does not separate applied %s from nominal %s", want, nominal)
	}
	why, next := raiderCard(nil, in)
	sum, seen := new(big.Rat), false
	for _, l := range why {
		m := d27Why.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		v, _ := new(big.Rat).SetString(m[2])
		sum.Add(sum, v)
		if m[1] == "Preparation" {
			seen = true
			if m[2] != want || m[2] == nominal {
				t.Errorf("Why Preparation −%s, want the applied −%s (nominal −%s): %q", m[2], want, nominal, l)
			}
		}
	}
	if !seen {
		t.Fatalf("no Preparation loss line in Why: %q", why)
	}
	for _, l := range next {
		for _, m := range d27Next.FindAllStringSubmatch(l, -1) {
			if m[2] == "Preparation" && m[1] != want {
				t.Errorf("Next Preparation −%s, want the applied −%s: %q", m[1], want, l)
			}
		}
	}
	if gap := big.NewRat(1000-in.Night.Tenths.V, 10); sum.Cmp(gap) > 0 {
		t.Errorf("Why losses add up to %s, more than the gap %s: %q", sum.FloatString(1), gap.FloatString(1), why)
	}
}
