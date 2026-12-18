package pipeline

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Independent factcheck of the log-a render (1.9.8): each test pins one of
// its rules for the EXPLAIN text. Display only; no score changes.

// Rule 1 and 10: generic outcomes ("stay alive", "raise damage", "heal
// more", "keep casting", "avoid dying") are not fixes. A fix names a log
// fact and an executable response.
func TestFactcheckNoGenericCoaching(t *testing.T) {
	for name, in := range explainVariants(t) {
		_, next := explainShown(in)
		for _, l := range next {
			for _, generic := range []string{"Stay alive", "Raise boss damage", "Heal more", "Keep casting", "Avoid dying"} {
				if strings.HasPrefix(l, generic) {
					t.Errorf("%s: generic coaching shown: %q", name, l)
				}
			}
		}
	}
	in := dpsInput(t)
	in.Night.Fights[0].Parts[4] = part("preparation", 0, counts("enchant_missing.back", 1, "measured.enchants", 1, "points_tenths.enchants", 0))
	in.Summary.Parts["preparation"] = rat(0)
	_, next := explainShown(in)
	if !reflect.DeepEqual(next, []string{"Prepare: enchant back (−11.1 points on Preparation)"}) {
		t.Fatalf("next %q", next)
	}
}

// Rule 7: a mechanic's role restriction applies before a hit counts as
// avoidable. Wild Slash on Bandalar excludes tanks.
func TestFactcheckAvoidableRespectsMechanicRoles(t *testing.T) {
	f := explainFight("b1", false)
	f.EncounterID = 3337
	f.Players = []model.Actor{{ID: "tank"}, {ID: "dps"}}
	f.Roles = map[string]string{"tank": "tank", "dps": "dps"}
	f.Events = []model.Event{dmg("tank", 1250494, "Wild Slash", 5000, 0), dmg("tank", 1250494, "Wild Slash", 5000, 0), dmg("dps", 1250494, "Wild Slash", 3000, 0)}
	var tally AvoidTally
	tally.Add(f, testConfig(t))
	if !reflect.DeepEqual(tally.Raid, map[string]AvoidHits{"Wild Slash": {Hits: 1, Damage: 3000}}) || tally.Player["tank"] != nil {
		t.Fatalf("raid %+v tank %+v", tally.Raid, tally.Player["tank"])
	}
}

// Rule 4: activity compares pooled active time with a role median weighted
// by pull length, names what it counts, and never prints both sides equal.
func TestFactcheckActivityDurationMatched(t *testing.T) {
	in := dpsInput(t)
	f2 := explainFight("f2", true)
	f2.DurationMs = model.Some(120000)
	in.Fights["f2"] = f2
	fs2 := in.Night.Fights[0]
	fs2.FightID = "f2"
	fs2.Parts = append([]model.Part(nil), fs2.Parts...)
	// 60 s at a 1/2 median and 120 s at a 3/4 median: 66.7 % by length (the
	// plain mean would be 62.5 %). Own: 30 s + 78 s of 180 s = 60 %.
	fs2.Parts[1] = part("activity", 700, counts("active_ms", 78000, "fight_ms", 120000, "baseline_active_num", 3, "baseline_active_den", 4, "baseline_players", 4))
	in.Night.Fights = append(in.Night.Fights, fs2)
	why, next := explainShown(in)
	if why[1] != "Activity 70.0 (−8.3): active 60.0% of the pull (casts, global cooldowns and melee) against a role median of 66.7% weighted by pull length" {
		t.Fatalf("activity line %q", why[1])
	}
	for _, l := range next {
		if strings.Contains(l, "ctive") {
			t.Fatalf("activity advice %q", l)
		}
	}
	in.Night.Fights = in.Night.Fights[:1]
	in.Night.Fights[0].Parts[1].Evidence.Counts["active_ms"] = 29900 // 49.8 % against 50 %
	why, _ = explainShown(in)
	if !strings.Contains(why[1], "active 49.8% of the pull") || !strings.HasSuffix(why[1], "role median of 50.0% weighted by pull length") {
		t.Fatalf("equal rounding not split: %q", why[1])
	}
}

// Rule 5: a healer's equal share is computed per pull with that pull's team
// size, and the low-health threshold is named.
func TestFactcheckHealerShareMatchedPerPull(t *testing.T) {
	in := dpsInput(t)
	in.Summary.Role = "healer"
	in.Night.Fights[0].Role = "healer"
	in.Night.Fights[0].Parts[0] = part("output", 500, counts("low_health_effective", 1000, "team_low_health_effective", 4000, "baseline_players", 4))
	fs2 := in.Night.Fights[0]
	fs2.FightID = "f2"
	fs2.Parts = append([]model.Part(nil), fs2.Parts...)
	fs2.Parts[0] = part("output", 500, counts("low_health_effective", 1000, "team_low_health_effective", 4000, "baseline_players", 2))
	in.Fights["f2"] = explainFight("f2", true)
	in.Night.Fights = append(in.Night.Fights, fs2)
	in.Summary.Parts["output"] = rat(500)
	why, _ := explainShown(in)
	// Equal shares: 4000/4 + 4000/2 = 3000 of 8000 = 38 %, not 1/4.
	want := "25.0% of the healers' healing on players at or below 50% health (absorbs included), against an equal share of 37.5% matched per pull (2–4 healers)"
	if !strings.HasPrefix(why[0], "Output 50.0 (") || !strings.HasSuffix(why[0], want) {
		t.Fatalf("healer line %q", why[0])
	}
}

// Scoring 1.10.5: under the answered-healing Output the healer line states
// answered healing (heals answering damage taken, plus consumed absorbs)
// against the equal share matched per pull, not the low-health healing that
// no longer scores.
func TestFactcheckHealerAnsweredShare(t *testing.T) {
	in := dpsInput(t)
	in.Summary.Role = "healer"
	in.Night.Fights[0].Role = "healer"
	in.Night.Fights[0].Parts[0] = part("output", 500, counts("low_health_effective", 900, "team_low_health_effective", 1000, "answered_effective", 1000, "answered_absorb", 500, "team_answered", 6000, "baseline_players", 4))
	in.Summary.Parts["output"] = rat(500)
	why, _ := explainShown(in)
	want := "25.0% of the healers' answered healing (heals that answered damage the player had taken this pull, absorbs included), against an equal share of 25.0% matched per pull (4 healers)"
	if !strings.HasPrefix(why[0], "Output 50.0 (") || !strings.HasSuffix(why[0], want) {
		t.Fatalf("healer line %q", why[0])
	}
}

// Rule 3: output names its scope: the pulls, boss versus trash, and that
// it is a mean of per-pull ratios with each pull weighted equally.
func TestFactcheckOutputNamesItsScope(t *testing.T) {
	in := dpsInput(t)
	trash := explainFight("t1", true)
	trash.Boss = false
	in.Fights["t1"] = trash
	fs2 := in.Night.Fights[0]
	fs2.FightID = "t1"
	in.Night.Fights = append(in.Night.Fights, fs2)
	why, _ := explainShown(in)
	want := ": 0.50× the same-role median boss damage, pooled over 1 boss pull (own boss damage ÷ role median rate × pull length; trash excluded; 4 same-role peers); alive 50% of those pulls, time dead counts as zero"
	if !strings.HasSuffix(why[0], want) {
		t.Fatalf("output line %q", why[0])
	}
}

// Rule 6: the charged count and the killing-blow histogram are on separate,
// named death sets.
func TestFactcheckChargedDeathsAndKillersSeparate(t *testing.T) {
	in := dpsInput(t)
	in.Deaths = []DeathView{{KilledBy: "Shadow Bolt"}, {KilledBy: "melee"}}
	why, _ := explainShown(in)
	if !slices.Contains(why, "Mechanics 60.0 (−8.9): 1 death charged to you (your own deaths in counted boss pulls: 2; killing blows: Shadow Bolt (1), melee (1))") {
		t.Fatalf("mechanics line missing: %q", why)
	}
}

// Rule 8: the wipes line names the base multiplier and the factors that
// scale it, instead of claiming every wipe weighs the same.
func TestFactcheckWipesLineNamesTheBaseWeight(t *testing.T) {
	in := dpsInput(t)
	in.Fights["f1"] = explainFight("f1", false)
	in.Config.Scoring.Night.ProgressRule = "off" // E3's progress rule has its own wording
	why, _ := explainShown(in)
	if l := why[len(why)-1]; l != "Wipes: 1 of 1 counted boss fights were wipes (1 at 0.5 of a kill; before the coverage factor)" {
		t.Fatalf("wipes line %q", l)
	}
}

// Rules 2, 6 and 9: the wipe list is a first-death timeline, not a causal
// claim. A cause label is shown only for a proven one-shot (the killing hit
// at or above max health); deaths by a labelled ability count every killing
// blow and say how many were classified avoidable; "not engaged" names its
// source-observed predicate.
func TestFactcheckSummaryTimelineAndDeathCounts(t *testing.T) {
	oneShot := DeathView{Time: "20:01:02.000", Player: "P3", KilledBy: "melee", Cause: model.CauseUnavoidable, killAmount: 7262, killMaxHP: 6300}
	partial := DeathView{Time: "20:02:00.000", Player: "P4", KilledBy: "Heaven's Wrath", Cause: model.CauseUnavoidable, killAmount: 2660, killMaxHP: 5660}
	aggro := DeathView{Time: "20:03:00.000", Player: "P5", KilledBy: "melee", Cause: model.CausePulledAggro}
	wipes := []WipeView{
		{Number: 1, Fight: "Old Gloomlurker", Duration: "38s", HasFirst: true, First: oneShot},
		{Number: 2, Fight: "Bandalar", Duration: "1m10s", HasFirst: true, First: partial},
		{Number: 3, Fight: "Bandalar", Duration: "3m43s", HasFirst: true, First: aggro},
		{Number: 4, Fight: "Old Gloomlurker", Duration: "7.5s", fightID: "f4"},
	}
	water := func(cause string) DeathView {
		return DeathView{Fight: "Gharalis the Abyssal", KilledBy: "Boiling Water", Cause: cause}
	}
	deaths := []DeathView{water(model.CauseAvoidable), water(model.CauseUnhealed), water(model.CauseUnavoidable), {Fight: "trash", KilledBy: "Boiling Water", Cause: model.CauseAvoidable}}
	s := RaidSummary(RaidSummaryInput{Wipes: wipes, Deaths: deaths, Labelled: true, Avoid: map[string]AvoidHits{"Boiling Water": {Hits: 9, Damage: 9000}}, Dropped: []model.DroppedPull{{FightID: "f4", Observed: 6, Present: 20}}})
	wantWipes := []string{
		"Wipe 1 · Old Gloomlurker · 38s: first death P3 at 20:01:02.000, killing blow melee for 7262 damage, 115% of max health (unavoidable or one-shot)",
		"Wipe 2 · Bandalar · 1m10s: first death P4 at 20:02:00.000, killing blow Heaven's Wrath for 2660 damage, 47% of max health",
		"Wipe 3 · Bandalar · 3m43s: first death P5 at 20:03:00.000, killing blow melee",
		"Wipe 4 · Old Gloomlurker · 7.5s: not engaged: 6 of 20 players took an active action in the pull (a cast, an attack, a direct heal, an interrupt or a dispel), under half; left out of the scores",
	}
	if !reflect.DeepEqual(s.WipeCauses, wantWipes) {
		t.Fatalf("wipes:\n%s", strings.Join(s.WipeCauses, "\n"))
	}
	wantAvoid := []string{"Boiling Water: 9 hits, 9000 damage", "Boiling Water was the killing blow in 3 boss-pull deaths; 1 of them classified avoidable and charged"}
	if !reflect.DeepEqual(s.Avoidable, wantAvoid) {
		t.Fatalf("avoidable:\n%s", strings.Join(s.Avoidable, "\n"))
	}
}
