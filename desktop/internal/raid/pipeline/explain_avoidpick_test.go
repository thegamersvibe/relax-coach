package pipeline

import (
	"math/big"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The imported most-hit regression predates the damage-first rule.
// The biggest hit total alone no longer beats a charged splash: compare
// with hits of the most damaging ability, including under the old tally.
func TestExplainAvoidFixComparesSplashWithDamageLeader(t *testing.T) {
	avoidInput := func(t *testing.T, c map[string]int64) ExplainInput {
		in := dpsInput(t)
		f := in.Fights["f1"]
		f.EncounterID = 3345
		in.Fights["f1"] = f
		base := counts("measured.avoidable", 1, "points_tenths.avoidable", 500, "avoidable_damage", 12000, "avoidable_max_health", 20000, "carrier_splash_hits", 4)
		for k, v := range c {
			base[k] = v
		}
		in.Night.Fights[0].Parts = []model.Part{part("mechanics", 500, base)}
		in.Summary.Parts = map[string]*big.Rat{"mechanics": rat(500)}
		in.Deaths = nil
		return in
	}
	avoidFix := func(next []string) string {
		for _, l := range next {
			if strings.HasPrefix(l, "Move out of ") || strings.HasPrefix(l, "Keep carrier splash") {
				return l
			}
		}
		return ""
	}

	// Admitted per-ability keys (1.8.0): Boiling Water most damage on 3
	// hits, Rotting Spit 6 hits.
	in := avoidInput(t, counts("avoidable_spell_1328846_hits", 3, "avoidable_spell_1328846_damage", 9000, "avoidable_spell_1263738_hits", 6, "avoidable_spell_1263738_damage", 3000))
	_, next, _ := explainPlayer(in)
	if got := avoidFix(next); !strings.HasPrefix(got, "Keep carrier splash off the raid: 4 carrier splash hits") {
		t.Fatalf("admitted: avoidable fix %q (next %q), want Keep carrier splash off the raid: 4 carrier splash hits", got, next)
	}

	// The flat tally (no admitted keys, rules before 1.8.0): same pick.
	in = avoidInput(t, nil)
	in.Config.Scoring.Version = "1.7.0"
	in.Avoidable = map[string]AvoidHits{"Boiling Water": {Hits: 3, Damage: 9000}, "Rotting Spit": {Hits: 6, Damage: 3000}}
	in.DamageTaken = 50000
	_, next, _ = explainPlayer(in)
	if got := avoidFix(next); !strings.HasPrefix(got, "Keep carrier splash off the raid: 4 carrier splash hits") {
		t.Fatalf("tally: avoidable fix %q (next %q), want Keep carrier splash off the raid: 4 carrier splash hits", got, next)
	}

	// Without a splash the old tally still shows the share of damage.
	in.Night.Fights[0].Parts[0].Evidence.Counts["carrier_splash_hits"] = 0
	_, next, _ = explainPlayer(in)
	if got := avoidFix(next); !strings.HasPrefix(got, "Move out of Boiling Water: 3 hits, 18% of your damage taken") {
		t.Errorf("flat leader: %q", got)
	}
	// Ties keep today's order (damage, then hits, then name): the splash
	// still wins a tie with the most-hit ability, and between two abilities
	// with equal hits the one with more damage is named.
	in = avoidInput(t, counts("avoidable_spell_1328846_hits", 3, "avoidable_spell_1328846_damage", 9000, "avoidable_spell_1263738_hits", 4, "avoidable_spell_1263738_damage", 3000))
	_, next, _ = explainPlayer(in)
	if got := avoidFix(next); !strings.HasPrefix(got, "Keep carrier splash off the raid: 4 carrier splash hits") {
		t.Fatalf("splash tie: avoidable fix %q", got)
	}
	in = avoidInput(t, counts("carrier_splash_hits", 0, "avoidable_spell_1328846_hits", 6, "avoidable_spell_1328846_damage", 9000, "avoidable_spell_1263738_hits", 6, "avoidable_spell_1263738_damage", 3000))
	_, next, _ = explainPlayer(in)
	if got := avoidFix(next); !strings.HasPrefix(got, "Move out of Boiling Water: 6 hits") {
		t.Fatalf("ability tie: avoidable fix %q", got)
	}
}
