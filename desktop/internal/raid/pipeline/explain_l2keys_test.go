package pipeline

import (
	"math/big"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// With the avoidable PR (L2) in the batch, the mechanics part carries the
// admitted hits per ability (avoidable_spell_<id>_hits/_damage). EXPLAIN
// shows those, never the raw all-hit tally: an exempt or late hit is not
// shown as the player's avoidable hit.
func TestExplainAvoidableUsesAdmittedPerAbilityKeys(t *testing.T) {
	in := dpsInput(t)
	f := in.Fights["f1"]
	f.EncounterID = 3345
	in.Fights["f1"] = f
	in.Night.Fights[0].Parts = []model.Part{part("mechanics", 900, counts("measured.avoidable", 1, "points_tenths.avoidable", 900, "avoidable_spell_1328846_hits", 2, "avoidable_spell_1328846_damage", 4000, "avoidable_damage", 4000, "avoidable_max_health", 20000))}
	in.Summary.Parts = map[string]*big.Rat{"mechanics": rat(900)}
	in.Deaths = nil
	in.Avoidable = map[string]AvoidHits{"Boiling Water": {Hits: 5, Damage: 9000}}
	in.DamageTaken = 50000
	why, next := explainShown(in)
	if l := lineOf(why, "Mechanics"); !strings.HasSuffix(l, "avoidable: 2 hits of Boiling Water (20% of max health taken)") {
		t.Fatalf("mechanics line %q", l)
	}
	if len(next) == 0 || !strings.HasPrefix(next[0], "Move out of Boiling Water: 2 hits (") {
		t.Fatalf("next %q", next)
	}
}

// The carrier total falls back to the per-aura keys when only those exist.
func TestExplainCarrierFromPerAuraKeys(t *testing.T) {
	in := dpsInput(t)
	in.Night.Fights[0].Parts = []model.Part{part("mechanics", 960, counts("measured.avoidable", 1, "points_tenths.avoidable", 960, "carrier_aura_1263735_hits", 4))}
	in.Summary.Parts = map[string]*big.Rat{"mechanics": rat(960)}
	in.Deaths = nil
	why, next := explainShown(in)
	if l := lineOf(why, "Mechanics"); !strings.HasSuffix(l, "4 carrier splash hits") {
		t.Fatalf("mechanics line %q", l)
	}
	if len(next) == 0 || !strings.HasPrefix(next[0], "Keep carrier splash off the raid: 4 carrier splash hits (") {
		t.Fatalf("next %q", next)
	}
}

// Owner ruling: E1d ("died with a survival ability ready") is frozen in its
// log-only form. No rendered line says a tool was ready, off cooldown or
// usable at death.
func TestExplainNeverSaysReadyAtDeath(t *testing.T) {
	bad := regexp.MustCompile(`(?i)\bready\b|off cooldown|usable|available at death|had \S+ up`)
	for name, in := range explainVariants(t) {
		why, next := explainShown(in)
		for _, l := range append(why, next...) {
			if bad.MatchString(l) {
				t.Fatalf("%s: %q", name, l)
			}
		}
	}
	s := RaidSummary(RaidSummaryInput{Wipes: []WipeView{{Number: 1, Fight: "Old Gloomlurker", Duration: "1:00", HasFirst: true, First: DeathView{Player: "P1", Time: "0:30", KilledBy: "Shadow Bolt"}}}})
	for _, l := range append(append(s.WipeCauses, s.Avoidable...), s.KillsDiffer...) {
		if bad.MatchString(l) {
			t.Fatalf("summary %q", l)
		}
	}
}

// With the avoidable PR's keys present, the raid-wide avoidable list sums the
// admitted per-ability hits over every player's pulls, not the flat tally.
func TestAdmittedRaidAvoidableSumsPerAbilityKeys(t *testing.T) {
	f := explainFight("g1", false)
	f.EncounterID = 3345
	mech := func(hits, dmg int) model.FightScore {
		return model.FightScore{FightID: "g1", Role: "dps", Tenths: model.Some(int64(900)), Parts: []model.Part{part("mechanics", 900, counts("avoidable_spell_1328846_hits", hits, "avoidable_spell_1328846_damage", dmg))}}
	}
	scores := []model.NightScore{{PlayerID: "p", Fights: []model.FightScore{mech(2, 4000)}}, {PlayerID: "q", Fights: []model.FightScore{mech(1, 1500)}}}
	got, ok := AdmittedRaidAvoidable(scores, map[string]model.Fight{"g1": f}, testConfig(t))
	if !ok || !reflect.DeepEqual(got, map[string]AvoidHits{"Boiling Water": {Hits: 3, Damage: 5500}}) {
		t.Fatalf("admitted %v %+v", ok, got)
	}
	// Under 1.8.0 rules no key is an authoritative zero (every hit exempt),
	// never a fall back to the tally (#185 B5); older rules fall back.
	if got, ok := AdmittedRaidAvoidable([]model.NightScore{{PlayerID: "p"}}, nil, testConfig(t)); !ok || len(got) != 0 {
		t.Fatalf("no keys under 1.8.0: %v %+v", ok, got)
	}
	legacy := testConfig(t)
	legacy.Scoring.Version = "1.7.1"
	if _, ok := AdmittedRaidAvoidable([]model.NightScore{{PlayerID: "p"}}, nil, legacy); ok {
		t.Fatal("no keys under older rules must fall back to the tally")
	}
}
