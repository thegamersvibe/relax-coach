package pipeline

import (
	"math/big"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Factcheck, second pass (1.9.8): the binding items left after the first
// pass. Display only; no score changes.

// Rule 8: the wipes line shows each wipe's actual weight under the score's
// rule (base wipe weight, times the short-fight weight for a low-confidence
// pull), grouped, before the coverage factor.
func TestFactcheckWipesLineShowsActualWeights(t *testing.T) {
	in := dpsInput(t)
	in.Config.Scoring.Night.ProgressRule = "off" // flat rule; progress and farm weights: TestExplainWipesLineFollowsProgressRule
	in.Fights["f1"] = explainFight("f1", false)
	why, _ := explainShown(in)
	if l := why[len(why)-1]; l != "Wipes: 1 of 1 counted boss fights were wipes (1 at 0.5 of a kill; before the coverage factor)" {
		t.Fatalf("one wipe %q", l)
	}
	for _, id := range []string{"f2", "f3"} {
		f := explainFight(id, false)
		fs := in.Night.Fights[0]
		fs.FightID = id
		if id == "f2" {
			f.DurationMs = model.Some(30000)
			fs.Flags = []string{"lowConfidenceFight"}
		}
		in.Fights[id] = f
		in.Night.Fights = append(in.Night.Fights, fs)
	}
	kill := explainFight("k", true)
	fk := in.Night.Fights[0]
	fk.FightID = "k"
	in.Fights["k"] = kill
	in.Night.Fights = append(in.Night.Fights, fk)
	why, _ = explainShown(in)
	if l := why[len(why)-1]; l != "Wipes: 3 of 4 counted boss fights were wipes (2 at 0.5 of a kill, 1 short at 0.25; before the coverage factor)" {
		t.Fatalf("mixed wipes %q", l)
	}
}

// Rule 3: boss output is boss pulls only, pooled: own boss damage over the
// role median rate times each pull's length; alive over the same pulls.
func TestFactcheckOutputBossOnlyPooled(t *testing.T) {
	in := dpsInput(t)
	f2 := explainFight("f2", true)
	f2.DurationMs = model.Some(120000)
	in.Fights["f2"] = f2
	fs2 := in.Night.Fights[0]
	fs2.FightID = "f2"
	fs2.Parts = append([]model.Part(nil), fs2.Parts...)
	fs2.Parts[0] = part("output", 1000, counts("boss_damage", 18000, "fight_ms", 120000, "alive_ms", 120000, "baseline_damage_num", 1, "baseline_damage_den", 10, "baseline_players", 4))
	trash := explainFight("t1", true)
	trash.Boss = false
	in.Fights["t1"] = trash
	fst := in.Night.Fights[0]
	fst.FightID = "t1"
	fst.Parts = append([]model.Part(nil), fst.Parts...)
	fst.Parts[0] = part("output", 1000, counts("boss_damage", 60000, "fight_ms", 60000, "alive_ms", 0, "baseline_damage_num", 1, "baseline_damage_den", 10, "baseline_players", 9))
	in.Night.Fights = append(in.Night.Fights, fs2, fst)
	why, _ := explainShown(in)
	// 3000 + 18000 own against 6000 + 12000 at the median rate: 1.17×, not
	// the 1.00× mean of ratios; the trash pull is out. Alive 150 of 180 s.
	want := ": 1.17× the same-role median boss damage, pooled over 2 boss pulls (own boss damage ÷ role median rate × pull length; trash excluded; 4 same-role peers); alive 83% of those pulls, time dead counts as zero"
	if !strings.HasSuffix(why[0], want) {
		t.Fatalf("output line %q", why[0])
	}
}

// Rule 4 and 5: the gap is shown to one decimal on both sides.
func TestFactcheckSharesToOneDecimal(t *testing.T) {
	in := dpsInput(t)
	in.Night.Fights[0].Parts[1].Evidence.Counts["active_ms"] = 41322 // 68.87 %
	in.Night.Fights[0].Parts[1].Evidence.Counts["baseline_active_num"] = 7342
	in.Night.Fights[0].Parts[1].Evidence.Counts["baseline_active_den"] = 10000
	why, _ := explainShown(in)
	if l := lineOf(why, "Activity"); !strings.HasSuffix(l, "active 68.9% of the pull (casts, global cooldowns and melee) against a role median of 73.4% weighted by pull length") {
		t.Fatalf("activity %q", l)
	}
}

// Rule 10 and 11: a survival tool "ready at death" is not a next-raid fix
// (and E1d, its data, is cut from 1.9.8: TestExplainHasNoE1dInput).
func TestFactcheckNoSurvivalToolFix(t *testing.T) {
	in := dpsInput(t)
	why, next := explainShown(in)
	for _, l := range append(why, next...) {
		if strings.HasPrefix(l, "Use ") || strings.Contains(l, "ready") {
			t.Fatalf("survival-tool fix %q", l)
		}
	}
}

// Rule 1: boss melee swings taken are not a fact with a consequence; an
// aggro episode is, and its fix names it.
func TestFactcheckNoSwingFiller(t *testing.T) {
	in := dpsInput(t)
	in.Night.Fights[0].Parts[2] = part("mechanics", 600, counts("owned_deaths", 1, "measured.deaths", 1, "points_tenths.deaths", 600, "measured.boss_swings", 1, "points_tenths.boss_swings", 400, "boss_swings_taken", 3))
	why, next := explainShown(in)
	for _, l := range append(why, next...) {
		if strings.Contains(l, "swing") || strings.HasPrefix(l, "Stay off") {
			t.Fatalf("swing filler %q", l)
		}
	}
	in.Night.Fights[0].Parts[2].Evidence.Counts["aggro_episodes"] = 2
	why, next = explainShown(in)
	if l := lineOf(why, "Mechanics"); !strings.HasSuffix(l, "; 2 aggro episodes") {
		t.Fatalf("aggro %q", l)
	}
	if len(next) != 1 || !strings.HasPrefix(next[0], "Stay off the boss's threat: 2 aggro episodes (a cause of the −") {
		t.Fatalf("aggro fix %q", next)
	}
}

// Rule 10 and 12: fixes are ranked by the points their own cause lost, not
// by the whole part's loss; a mechanics fix carries its measure's share.
func TestFactcheckFixesRankedByCauseLoss(t *testing.T) {
	in := dpsInput(t)
	f := in.Fights["f1"]
	f.EncounterID = 3345
	in.Fights["f1"] = f
	in.Night.Fights[0].Parts[2] = part("mechanics", 638, counts("owned_deaths", 1, "measured.deaths", 1, "points_tenths.deaths", 600, "measured.avoidable", 1, "points_tenths.avoidable", 700, "avoidable_spell_1328846_hits", 3, "avoidable_spell_1328846_damage", 3000))
	in.Summary.Parts["mechanics"] = big.NewRat(6375, 100)
	in.Night.Fights[0].Parts[4] = part("preparation", 500, counts("enchant_missing.back", 1, "measured.enchants", 1, "points_tenths.enchants", 500))
	in.Summary.Parts["preparation"] = rat(500)
	_, next := explainShown(in)
	// Applied losses (COMPILED D27): the published gap of 40.0 split by weight
	// × missing points on the pull. Mechanics loses 5.7 and Preparation 1.0,
	// so Mechanics' cause ranks first (nominal, before D27: Preparation 5.6
	// over Mechanics 8.1's avoidable share of 2.5). The avoidable share ranks
	// but is not shown as points (#185 B6).
	want := []string{"Move out of Boiling Water: 3 hits (a cause of the −5.7 points on Mechanics)", "Prepare: enchant back (−1.0 points on Preparation)"}
	if !reflect.DeepEqual(next, want) {
		t.Fatalf("next %q", next)
	}
}

// Rule 11: the kill reference is external, linked, dated, per player-minute
// and names its sample.
// factcheck2 (external-provenance): a homepage link cannot certify an
// external rate, and the specific sample reports and their uncertainty are
// not in the app. No line is better than an unsupported one: the external
// kill reference does not render.
func TestFactcheckKillReferenceDoesNotRender(t *testing.T) {
	if s := RaidSummary(RaidSummaryInput{Encounters: []int64{3338, 3345, 3062}}); s.KillsDiffer != nil {
		t.Fatalf("kill reference %q", s.KillsDiffer)
	}
}

// factcheck2 (role-eligibility): the raid-wide avoidable list applies the
// same night-role exclusion as the player lines: a night tank's Wild Slash
// hits from DPS-classified pulls are not raid avoidable mistakes.
func TestRaidAvoidableRespectsNightRole(t *testing.T) {
	f := explainFight("b1", false)
	f.EncounterID = 3337
	f.Players = []model.Actor{{ID: "t"}, {ID: "d"}}
	f.Roles = map[string]string{"t": "dps", "d": "dps"}
	f.Events = []model.Event{dmg("t", 1250494, "Wild Slash", 5000, 0), dmg("t", 1250494, "Wild Slash", 5000, 0), dmg("d", 1250494, "Wild Slash", 3000, 0)}
	var tally AvoidTally
	tally.Add(f, testConfig(t))
	got := RaidAvoidable(tally, map[string]string{"t": "tank", "d": "dps"})
	if !reflect.DeepEqual(got, map[string]AvoidHits{"Wild Slash": {Hits: 1, Damage: 3000}}) {
		t.Fatalf("raid avoidable %+v", got)
	}
}

// Rule 1 and 9: no "nothing to explain" placeholder; "not engaged" names
// the active-action predicate.
func TestFactcheckNoPlaceholderAndActiveEngagement(t *testing.T) {
	in := dpsInput(t)
	for k := range in.Summary.Parts {
		in.Summary.Parts[k] = rat(1000)
	}
	perfectNight(&in) // the night and pulls agree with the summary (COMPILED D27)
	if why, next := explainShown(in); why != nil || next != nil {
		t.Fatalf("why %q next %q", why, next)
	}
	s := RaidSummary(RaidSummaryInput{Wipes: []WipeView{{Number: 4, Fight: "Old Gloomlurker", Duration: "7.5s", fightID: "f4"}}, Dropped: []model.DroppedPull{{FightID: "f4", Observed: 7, Present: 20}}})
	want := "Wipe 4 · Old Gloomlurker · 7.5s: not engaged: 7 of 20 players took an active action in the pull (a cast, an attack, a direct heal, an interrupt or a dispel), under half; left out of the scores"
	if !slices.Equal(s.WipeCauses, []string{want}) {
		t.Fatalf("wipes %q", s.WipeCauses)
	}
}
