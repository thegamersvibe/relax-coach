package pipeline

import (
	"math/big"
	"regexp"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// #185 B3: a fight the score left out (its core part unmeasured while another
// fight measured it) is never in the Why line or the Next-raid fixes.
func TestReview185ExcludedFightNotExplained(t *testing.T) {
	in := dpsInput(t)
	kill, wipe := explainFight("f1", true), explainFight("f2", false)
	wipe.StartMs = 100000
	in.Fights = map[string]model.Fight{"f1": kill, "f2": wipe}
	in.Night.Fights[0].Parts[2] = part("mechanics", 600, counts("owned_deaths", 1, "measured.deaths", 1, "points_tenths.deaths", 600))
	dropped := model.FightScore{FightID: "f2", PlayerID: "p", Role: "dps", Tenths: model.Some(500), UnrankedReason: model.CorePartReason("output"), Parts: []model.Part{
		{Name: "output", Evidence: model.Evidence{Counts: counts("measured.boss_damage", 0)}},
		part("mechanics", 500, counts("measured.avoidable", 1, "points_tenths.avoidable", 500, "carrier_splash_hits", 5, "avoidable_damage", 0, "avoidable_max_health", 20000)),
	}}
	in.Night.Fights = append(in.Night.Fights, dropped)
	why, next, diag := explainPlayer(in)
	for _, l := range append(append(why, next...), diag...) {
		if strings.Contains(l, "Wipes:") || strings.Contains(l, "carrier splash") {
			t.Fatalf("left-out fight explained: %q", l)
		}
	}
}

// #185 B4: the farm cap is named only when it applies, and a capped farm wipe
// shows its capped weight (one kill and three farm wipes: 1/12 each).
func TestReview185FarmCapOnlyWhenItApplies(t *testing.T) {
	in := dpsInput(t)
	kill := explainFight("f1", true)
	base := in.Night.Fights[0]
	in.Fights = map[string]model.Fight{"f1": kill}
	in.Night.Fights = []model.FightScore{base}
	for i, id := range []string{"f2", "f3", "f4"} {
		w := explainFight(id, false)
		w.StartMs = int64(i+1) * 100000
		in.Fights[id] = w
		fs := base
		fs.FightID = id
		in.Night.Fights = append(in.Night.Fights, fs)
	}
	if got, want := wipesLine(in), "Wipes: 3 of 4 counted boss fights were wipes (3 farm at 1/12 of a kill; farm wipes after a kill tonight, capped together at 20% of the boss weight; before the coverage factor)"; got != want {
		t.Fatalf("capped:\n%s\nwant:\n%s", got, want)
	}
	// Farm wipes only (the kill is someone else's): no cap applies.
	in.Night.Fights = in.Night.Fights[1:3]
	if got, want := wipesLine(in), "Wipes: 2 of 2 counted boss fights were wipes (2 farm at 0.25 of a kill; before the coverage factor)"; got != want {
		t.Fatalf("farm only:\n%s\nwant:\n%s", got, want)
	}
}

// #185 B5: under 1.8.0 rules only admitted avoidable evidence explains, an
// authoritative zero (every hit exempt) included: exempt Boiling Water hits
// never show and never take the carrier splash's fix.
func TestReview185ExemptHitsNeverExplain(t *testing.T) {
	in := dpsInput(t)
	f := in.Fights["f1"]
	f.EncounterID = 3345
	in.Fights["f1"] = f
	in.Night.Fights[0].Parts = []model.Part{part("mechanics", 800, counts("measured.avoidable", 1, "points_tenths.avoidable", 800, "avoidable_damage", 0, "avoidable_max_health", 20000, "carrier_splash_hits", 2))}
	in.Summary.Parts = map[string]*big.Rat{"mechanics": rat(800)}
	in.Deaths = nil
	in.Avoidable = map[string]AvoidHits{"Boiling Water": {Hits: 5, Damage: 9000}}
	in.DamageTaken = 50000
	_, next, diag := explainPlayer(in)
	for _, l := range append(next, diag...) {
		if strings.Contains(l, "Boiling Water") {
			t.Fatalf("exempt hits explained: %q", l)
		}
	}
	if len(next) == 0 || !strings.HasPrefix(next[0], "Keep carrier splash off the raid: 2 carrier splash hits") {
		t.Fatalf("next %q", next)
	}
	got, ok := AdmittedRaidAvoidable([]model.NightScore{{PlayerID: "p", Fights: in.Night.Fights}}, in.Fights, in.Config)
	if !ok || len(got) != 0 {
		t.Fatalf("raid avoidable %v %+v", ok, got)
	}
}

// #185 B6: a fix never shows a per-cause points figure (its share was taken
// on another basis than the part's weighted loss).
func TestReview185NoPerCausePoints(t *testing.T) {
	in := dpsInput(t)
	f := in.Fights["f1"]
	f.EncounterID = 3345
	in.Fights["f1"] = f
	in.Night.Fights[0].Parts[2] = part("mechanics", 638, counts("owned_deaths", 1, "measured.deaths", 1, "points_tenths.deaths", 600, "measured.avoidable", 1, "points_tenths.avoidable", 700, "avoidable_spell_1328846_hits", 3, "avoidable_spell_1328846_damage", 3000))
	in.Summary.Parts["mechanics"] = big.NewRat(6375, 100)
	_, next := explainShown(in)
	perCause := regexp.MustCompile(`−[0-9.]+ of the −`)
	found := false
	for _, l := range next {
		if perCause.MatchString(l) {
			t.Fatalf("per-cause points: %q", l)
		}
		if strings.HasPrefix(l, "Move out of Boiling Water: 3 hits") {
			found = true
			if !strings.HasSuffix(l, "(a cause of the −8.1 points on Mechanics)") {
				t.Fatalf("cause fix %q", l)
			}
		}
	}
	if !found {
		t.Fatalf("next %q", next)
	}
}
