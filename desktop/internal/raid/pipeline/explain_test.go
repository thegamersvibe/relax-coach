package pipeline

import (
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// EXPLAIN (1.9.8): a per-player "why" line per score part and the top one or
// two "next raid" fixes, built only from what the engine already computed
// (parts, evidence counts, death rows, rule-labelled avoidable hits). No new
// scoring: an unmeasured part says so and never gets a number or advice.

func counts(kv ...any) map[string]int64 {
	m := map[string]int64{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = int64(kv[i+1].(int))
	}
	return m
}

func part(name string, tenths int64, c map[string]int64) model.Part {
	return model.Part{Name: name, Tenths: model.Some(tenths), Coverage: 100, Baseline: "role", Evidence: model.Evidence{Counts: c}}
}

func explainFight(id string, kill bool) model.Fight {
	return model.Fight{ID: id, EncounterID: 3062, Name: "Old Gloomlurker", Boss: true, Success: model.Some(map[bool]int64{true: 1, false: 0}[kill]), DurationMs: model.Some(60000), Specs: map[string]string{"p": "ROGUE.combat"}}
}

func rat(v int64) *big.Rat { return big.NewRat(v, 10) }

// A DPS who died halfway: output is the biggest weighted loss, so it leads
// "next raid", with the alive share as the concrete driver.
func dpsInput(t *testing.T) ExplainInput {
	f := explainFight("f1", true)
	fs := model.FightScore{FightID: "f1", PlayerID: "p", Role: "dps", Tenths: model.Some(600), Coverage: 90, Parts: []model.Part{
		part("output", 0, counts("boss_damage", 3000, "fight_ms", 60000, "alive_ms", 30000, "baseline_damage_num", 1, "baseline_damage_den", 10, "baseline_players", 4, "measured.boss_damage", 1, "points_tenths.boss_damage", 0)),
		part("activity", 700, counts("active_ms", 30000, "fight_ms", 60000, "alive_ms", 30000, "baseline_active_num", 1, "baseline_active_den", 2, "baseline_players", 4, "measured.active_time", 1, "points_tenths.active_time", 700)),
		part("mechanics", 600, counts("owned_deaths", 1, "measured.deaths", 1, "points_tenths.deaths", 600, "measured.avoidable", 0)),
		{Name: "utility", NotBuilt: true, Evidence: model.Evidence{Counts: counts("interrupts", 2, "dispels", 0)}},
		part("preparation", 1000, counts("potion_count", 3, "food_count", 2, "measured.stock", 1, "points_tenths.stock", 1000)),
	}}
	return ExplainInput{
		Night:   model.NightScore{PlayerID: "p", Tenths: model.Some(600), Coverage: 90, Fights: []model.FightScore{fs}},
		Summary: score.NightSummary{Role: "dps", Parts: map[string]*big.Rat{"output": rat(0), "activity": rat(700), "mechanics": rat(600), "preparation": rat(1000)}, ExcludedParts: []string{"utility"}},
		Fights:  map[string]model.Fight{"f1": f},
		Deaths:  []DeathView{{Fight: "Old Gloomlurker", Player: "P1", KilledBy: "Shadow Bolt", Cause: "unavoidable"}},
		Config:  testConfig(t),
	}
}

func TestExplainDPSLinesPerPart(t *testing.T) {
	why, _ := ExplainPlayer(dpsInput(t))
	// dps weights 35/25/20/10/10, utility not built: the included total is 90.
	want := []string{
		"Output 0.0 (−38.9): 0.50× the role median boss damage per second of the whole pull (1 fight, 4 same-role peers); alive 50% of the pull, time dead counts as zero",
		"Activity 70.0 (−8.3): active 50% of the pull (role median 50%)",
		"Mechanics 60.0 (−8.9): died 1× (charged deaths); killed by Shadow Bolt (1); avoidable: not measured; survival tools: not measured",
		"Utility: not built (interrupts 2, dispels 0 counted, not scored)",
		"Preparation 100.0: potions 3, food 2 in bags",
		"Wipes: 0 of 1 counted boss fights were wipes",
	}
	if !reflect.DeepEqual(why, want) {
		t.Fatalf("why lines:\n%s\nwant:\n%s", strings.Join(why, "\n"), strings.Join(want, "\n"))
	}
}

func TestExplainNextRaidPicksLargestLoss(t *testing.T) {
	_, next := ExplainPlayer(dpsInput(t))
	want := []string{
		"Stay alive longer: you were alive for 50% of the pull and dead time counts as zero (output 0.50× the role median)",
		"Avoid dying: died 1× (charged deaths); killed by Shadow Bolt (1)",
	}
	if !reflect.DeepEqual(next, want) {
		t.Fatalf("next raid:\n%s", strings.Join(next, "\n"))
	}
}

// An unmeasured part gets "not measured" and is never advised on.
func TestExplainUnmeasuredPartIsNeverAdvised(t *testing.T) {
	in := dpsInput(t)
	delete(in.Summary.Parts, "output")
	in.Night.Fights[0].Parts[0] = model.Part{Name: "output", Evidence: model.Evidence{Counts: counts("boss_damage", 3000, "fight_ms", 60000, "alive_ms", 30000, "baseline_players", 1)}}
	why, next := ExplainPlayer(in)
	if why[0] != "Output: not measured (no counted fight measured it)" {
		t.Fatalf("unmeasured output line %q", why[0])
	}
	for _, line := range next {
		if strings.Contains(line, "output") || strings.Contains(line, "alive") {
			t.Fatalf("advice on an unmeasured part: %q", line)
		}
	}
	if next[0] != "Avoid dying: died 1× (charged deaths); killed by Shadow Bolt (1)" {
		t.Fatalf("next raid %q", next)
	}
}

func TestExplainHealerShareLine(t *testing.T) {
	in := dpsInput(t)
	in.Summary.Role = "healer"
	in.Night.Fights[0].Role = "healer"
	in.Night.Fights[0].Parts[0] = part("output", 500, counts("low_health_effective", 1000, "team_low_health_effective", 4000, "baseline_players", 3, "measured.healer_team", 1, "measured.healer_individual", 1))
	in.Summary.Parts["output"] = rat(500)
	why, _ := ExplainPlayer(in)
	if !strings.HasPrefix(why[0], "Output 50.0 (") || !strings.HasSuffix(why[0], "): 25% of the healers' low-health healing (equal share 33%, 3 healers)") {
		t.Fatalf("healer line %q", why[0])
	}
}

func TestExplainExternalBaselineLine(t *testing.T) {
	in := dpsInput(t)
	p := part("output", 800, counts("compared_total", 120000, "compared_ms", 60000, "baseline_median_num", 1600, "baseline_median_den", 1, "measured.forever_dps", 1))
	p.Baseline, p.BaselineEntries = "external:forever-logs:2026-12-01", model.Some(42)
	in.Night.Fights[0].Parts[0] = p
	in.Summary.Parts["output"] = rat(800)
	why, _ := ExplainPlayer(in)
	if !strings.HasSuffix(why[0], "): 1.25× the forever-logs median for ROGUE.combat on Old Gloomlurker (baseline n=42, 2026-12-01)") {
		t.Fatalf("external line %q", why[0])
	}
}

// With L2's avoidable measure present, the mechanics line and the fix name
// the ability, its hits and its share of the player's damage taken.
func TestExplainAvoidableFromL2Data(t *testing.T) {
	in := dpsInput(t)
	in.Night.Fights[0].Parts[2] = part("mechanics", 300, counts("owned_deaths", 0, "measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 0, "avoidable_damage", 9000, "avoidable_max_health", 10000))
	in.Summary.Parts["mechanics"] = rat(300)
	in.Summary.Parts["output"] = rat(900)
	in.Night.Fights[0].Parts[0].Evidence.Counts["alive_ms"] = 60000
	in.Deaths = nil
	in.Avoidable = map[string]AvoidHits{"Boiling Water": {Hits: 3, Damage: 9000}, "Rotting Spit": {Hits: 1, Damage: 1000}}
	in.DamageTaken = 50000
	why, next := ExplainPlayer(in)
	if why[2] != "Mechanics 30.0 (−15.6): no charged deaths; avoidable: 3 hits of Boiling Water, 1 hit of Rotting Spit (90% of max health taken); survival tools: not measured" {
		t.Fatalf("mechanics line %q", why[2])
	}
	if next[0] != "Move out of Boiling Water: 3 hits, 18% of your damage taken" {
		t.Fatalf("next raid %q", next)
	}
}

func TestExplainNothingToFix(t *testing.T) {
	in := dpsInput(t)
	for k := range in.Summary.Parts {
		in.Summary.Parts[k] = rat(1000)
	}
	_, next := ExplainPlayer(in)
	if !reflect.DeepEqual(next, []string{"Nothing measured to fix: every measured part is within a point of 100"}) {
		t.Fatalf("next %q", next)
	}
	in.Summary = score.NightSummary{}
	why, next := ExplainPlayer(in)
	if len(why) != 1 || why[0] != "No scored fights: no part comparison" || len(next) != 0 {
		t.Fatalf("no-role explain %q / %q", why, next)
	}
}

func TestRaidSummaryLines(t *testing.T) {
	wipes := []WipeView{
		{Number: 1, Fight: "Old Gloomlurker", Duration: "1m2s", HasFirst: true, First: DeathView{Time: "20:01:02.000", Player: "P3", KilledBy: "Shadow Bolt", Cause: "unavoidable"}},
		{Number: 2, Fight: "Gharalis", Duration: "40s"},
	}
	avoid := map[string]AvoidHits{"Boiling Water": {Hits: 7, Damage: 21000}, "Rotting Spit": {Hits: 9, Damage: 4000}}
	deaths := []DeathView{{Cause: model.CauseAvoidable, Filter: "avoidable", KilledBy: "Boiling Water"}, {Cause: model.CauseAvoidable, Filter: "avoidable", KilledBy: "Boiling Water"}, {Cause: "unavoidable", KilledBy: "melee"}}
	s := RaidSummary(RaidSummaryInput{Wipes: wipes, Deaths: deaths, Avoid: avoid, Labelled: true})
	want := RaidSummaryView{
		WipeCauses: []string{"Wipe 1 · Old Gloomlurker · 1m2s: first death P3 at 20:01:02.000, killed by Shadow Bolt (unavoidable)", "Wipe 2 · Gharalis · 40s: no first death recorded"},
		Avoidable:  []string{"Boiling Water: 7 hits, 21000 damage", "Rotting Spit: 9 hits, 4000 damage", "Deaths to avoidable abilities: Boiling Water (2)"},
		Usage:      []string{"Consumables used tonight in kills vs wipes: not tracked", "Defensives used tonight in kills vs wipes: not tracked"},
	}
	if !reflect.DeepEqual(s, want) {
		t.Fatalf("summary %#v", s)
	}
	none := RaidSummary(RaidSummaryInput{})
	if !reflect.DeepEqual(none.Avoidable, []string{"Avoidable abilities: not measured (none enabled for these bosses in the rules)"}) || !reflect.DeepEqual(none.WipeCauses, []string{"No wipes."}) {
		t.Fatalf("empty summary %#v", none)
	}
}

// "What kills do differently" is a sample-based reference (public Forever
// logs, 30 kills and 30 long wipes per boss), counts only, shown for the
// bosses pulled tonight; never tonight's data and never scored.
func TestRaidSummaryKillReference(t *testing.T) {
	s := RaidSummary(RaidSummaryInput{Encounters: []int64{3345, 3338, 3345, 478}})
	want := []string{
		"Gharalis the Abyssal (sample-based reference, n=30 kills, 30 wipes; not tonight's data): kills use more Greater Stoneshield (20 casts in kills vs 8 in wipes), Major Healthstone (67 vs 33) and Shield Block (713 vs 354)",
		"Old Gloomlurker (sample-based reference, n=30 kills, 30 wipes; not tonight's data): wipes use more Healing Potion (105 casts in wipes vs 75 in kills) and Divine Shield (17 vs 9)",
	}
	if !reflect.DeepEqual(s.KillsDiffer, want) {
		t.Fatalf("kill reference %q", s.KillsDiffer)
	}
	if none := RaidSummary(RaidSummaryInput{Encounters: []int64{478}}); none.KillsDiffer != nil {
		t.Fatalf("reference for an unsampled boss %q", none.KillsDiffer)
	}
}

func dmg(dst string, spell int64, name string, amount, overkill int64) model.Event {
	return model.Event{Kind: model.Damage, Stream: model.StreamNone, Src: model.Actor{ID: "Creature-1"}, Dst: model.Actor{ID: dst}, SpellID: spell, SpellName: name, Amount: model.Some(amount), Overkill: model.Some(overkill)}
}

// Boiling Water is labelled avoidable (Hyjal evidence) on Gharalis; Rotting
// Spit counts only on event-level evidence, so a flat tally never counts it,
// even when a rule lists it. Labels never touch scores.
func TestAvoidTallyLabelsBoilingWaterNotRottingSpit(t *testing.T) {
	c := testConfig(t)
	f := explainFight("g1", false)
	f.EncounterID = 3345
	f.Players = []model.Actor{{ID: "p"}, {ID: "q"}}
	f.Events = []model.Event{
		dmg("p", 1328846, "Boiling Water", 3000, 0),
		dmg("p", 1328846, "Boiling Water", 3000, 1000),
		dmg("p", 1263738, "Rotting Spit", 2000, 0),
		dmg("p", 1263733, "Rotting Spit", 2000, 0),
		dmg("q", 99, "Shadow Bolt", 4000, 0),
		{Kind: model.Damage, Stream: model.SwingLanded, Src: model.Actor{ID: "Creature-1"}, Dst: model.Actor{ID: "p"}, Amount: model.Some(1000)},
	}
	var tally AvoidTally
	tally.Add(f, c)
	if got := tally.Player["p"]; !reflect.DeepEqual(got, map[string]AvoidHits{"Boiling Water": {Hits: 2, Damage: 5000}}) {
		t.Fatalf("p avoidable %+v", got)
	}
	if tally.Taken["p"] != 10000 || tally.Taken["q"] != 4000 {
		t.Fatalf("taken %+v", tally.Taken)
	}
	if !reflect.DeepEqual(tally.Raid, map[string]AvoidHits{"Boiling Water": {Hits: 2, Damage: 5000}}) || !tally.Labelled {
		t.Fatalf("raid tally %+v labelled %v", tally.Raid, tally.Labelled)
	}
	kill := explainFight("k", true)
	kill.EncounterID = 3345
	kill.Events = f.Events
	var none AvoidTally
	none.Add(model.Fight{ID: "t", EncounterID: 3345, Events: f.Events}, c) // trash: not a boss pull
	if len(none.Raid) != 0 {
		t.Fatalf("trash counted %+v", none.Raid)
	}
}

// Survival-tool advice only from L2's event-level "ready at death" data
// (E1d); without it the line says not measured and nothing is advised.
func TestExplainSurvivalToolOnlyFromReadyAtDeath(t *testing.T) {
	in := dpsInput(t)
	in.SurvivalReady = map[string]int64{"Divine Shield": 2}
	why, next := ExplainPlayer(in)
	if !strings.HasSuffix(why[2], "; survival tools: died 2× with Divine Shield ready") {
		t.Fatalf("mechanics line %q", why[2])
	}
	if !reflect.DeepEqual(next, []string{
		"Stay alive longer: you were alive for 50% of the pull and dead time counts as zero (output 0.50× the role median)",
		"Use Divine Shield: you died twice with it ready",
	}) {
		t.Fatalf("next %q", next)
	}
	in.SurvivalReady = nil
	_, next = ExplainPlayer(in)
	for _, l := range next {
		if strings.HasPrefix(l, "Use ") {
			t.Fatalf("survival advice without ready-at-death data: %q", l)
		}
	}
}

// log-a: the mean of many per-fight medians with large denominators must not
// overflow (it printed "role median 0%"); a loss that rounds to 0.0 is not
// printed, and a part losing under one point is not advised on.
func TestExplainActivityMedianManyFightsAndTinyLoss(t *testing.T) {
	in := dpsInput(t)
	base := in.Night.Fights[0]
	in.Night.Fights = nil
	for i := 0; i < 20; i++ {
		fs := base
		fs.Parts = append([]model.Part(nil), base.Parts...)
		fs.Parts[1] = part("activity", 700, counts("active_ms", 30000, "fight_ms", 60000, "baseline_active_num", 1000003*(i+1), "baseline_active_den", 2000006*(i+1)+1, "baseline_players", 4))
		in.Night.Fights = append(in.Night.Fights, fs)
	}
	in.Summary.Parts["mechanics"] = big.NewRat(4997, 50)
	why, next := ExplainPlayer(in)
	if !strings.HasSuffix(why[1], "(role median 50%)") {
		t.Fatalf("activity line %q", why[1])
	}
	if why[2] != "Mechanics 99.9: died 20× (charged deaths); killed by Shadow Bolt (1); avoidable: not measured; survival tools: not measured" {
		t.Fatalf("mechanics line %q", why[2])
	}
	for _, l := range next {
		if strings.HasPrefix(l, "Avoid dying") {
			t.Fatalf("advice on a sub-point loss: %q", l)
		}
	}
}

// A fix is a concrete change: a player at or above the role median on a part
// gets no "raise it" line for that part, even when it loses points.
func TestExplainNoAdviceAtOrAboveTheMedian(t *testing.T) {
	in := dpsInput(t)
	in.Night.Fights[0].Parts[0].Evidence.Counts["alive_ms"] = 60000
	in.Night.Fights[0].Parts[0].Evidence.Counts["boss_damage"] = 7200 // 1.2× the median
	in.Night.Fights[0].Parts[1].Evidence.Counts["active_ms"] = 31000  // above the 50% median
	in.Summary.Parts["output"] = rat(800)
	_, next := ExplainPlayer(in)
	if !reflect.DeepEqual(next, []string{"Avoid dying: died 1× (charged deaths); killed by Shadow Bolt (1)"}) {
		t.Fatalf("next %q", next)
	}
}

// When every part that lost points is at or above its reference, say so
// instead of leaving the block empty.
func TestExplainNoConcreteFixLine(t *testing.T) {
	in := dpsInput(t)
	in.Night.Fights[0].Parts[0].Evidence.Counts["alive_ms"] = 60000
	in.Night.Fights[0].Parts[0].Evidence.Counts["boss_damage"] = 7200
	in.Night.Fights[0].Parts[1].Evidence.Counts["active_ms"] = 31000
	in.Night.Fights[0].Parts[2].Evidence.Counts["owned_deaths"] = 0
	in.Summary.Parts["output"], in.Summary.Parts["mechanics"] = rat(800), rat(1000)
	in.Deaths = nil
	_, next := ExplainPlayer(in)
	if !reflect.DeepEqual(next, []string{"No concrete fix in the measured evidence: the parts that lost points are at or above the role reference or name no single cause"}) {
		t.Fatalf("next %q", next)
	}
}

// A wipe E4 left out of the scores (fewer than half the players engaged) says
// so in the raid summary instead of reading like an unexplained wipe.
func TestRaidSummaryMarksNotEngagedWipes(t *testing.T) {
	wipes := []WipeView{{Number: 1, Fight: "Old Gloomlurker", Duration: "7.5s", fightID: "f2"}, {Number: 2, Fight: "Old Gloomlurker", Duration: "40s", fightID: "f3"}}
	s := RaidSummary(RaidSummaryInput{Wipes: wipes, Dropped: []model.DroppedPull{{FightID: "f2", Observed: 6, Present: 20}}})
	want := []string{"Wipe 1 · Old Gloomlurker · 7.5s: not engaged (6 of 20 players observed), left out of the scores", "Wipe 2 · Old Gloomlurker · 40s: no first death recorded"}
	if !reflect.DeepEqual(s.WipeCauses, want) {
		t.Fatalf("wipes %q", s.WipeCauses)
	}
}

// E3: the wipes line says how tonight's wipes weigh: progress wipes as a
// kill, farm wipes (after a kill of the same boss and difficulty) at the farm
// weight under the cap; "off" keeps the flat weight.
func TestExplainWipesLineFollowsProgressRule(t *testing.T) {
	in := dpsInput(t)
	kill, w1, w2, w3 := explainFight("f1", true), explainFight("f2", false), explainFight("f3", false), explainFight("f4", false)
	w1.StartMs, kill.StartMs, w2.StartMs, w3.StartMs = 0, 100000, 200000, 300000
	in.Fights = map[string]model.Fight{"f1": kill, "f2": w1, "f3": w2, "f4": w3}
	base := in.Night.Fights[0]
	in.Night.Fights = nil
	for _, id := range []string{"f2", "f1", "f3", "f4"} {
		fs := base
		fs.FightID = id
		in.Night.Fights = append(in.Night.Fights, fs)
	}
	if got, want := wipesLine(in), "Wipes: 3 of 4 counted boss fights were wipes: 1 progress (each weighs as a kill), 2 farm after a kill tonight (each 0.25 of a kill, together at most 20% of the boss weight)"; got != want {
		t.Fatalf("tonight:\n%s\nwant:\n%s", got, want)
	}
	in.Config.Scoring.Night.ProgressRule = "off"
	if got, want := wipesLine(in), "Wipes: 3 of 4 counted boss fights were wipes (each weighs 0.5 of a kill)"; got != want {
		t.Fatalf("off:\n%s\nwant:\n%s", got, want)
	}
}
