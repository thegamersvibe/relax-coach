package score_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// W3 tank survival wired into the night (15 Dec plan B+1, B+3, B+4, B+7; D2 =
// a, 16 Dec): two night-pooled O/E measures, boss_avoided and
// boss_crit_crush, scored on ratio_points (avoided O/E, crit+crush E/O) and
// written as the same night value into the mechanics part of every raid boss
// pull where he held the tank role and took a boss swing. They are read only
// when the producer passes MeleeCellsReady and the rules carry melee cells.
// Synthetic units only.

// w3Pull is fixture's raid boss pull (encounter 7) with a warrior tank (0),
// a dps (1) and a healer (2); the boss swings avoided times and lands landed
// hits on the tank, critCrush of them crit or crushing.
func w3Pull(id string, avoided, landed, critCrush int) model.Fight {
	f := fixture("tank", "dps", "healer")
	f.ID = id
	f.Specs = map[string]string{f.Players[0].ID: "WARRIOR.protection", f.Players[1].ID: "WARRIOR.fury", f.Players[2].ID: "PRIEST.holy"}
	boss := model.Actor{ID: f.BossUnits[0]}
	for i := range avoided {
		f.Events = append(f.Events, model.Event{TimeMs: 120000 + int64(i), Kind: model.Missed, Sub: model.SubSwingMissed, Src: boss, Dst: f.Players[0], MissType: "DODGE"})
	}
	for i := range landed {
		f.Events = append(f.Events, model.Event{TimeMs: 130000 + int64(i), Kind: model.Damage, Sub: model.SubSwingDamageLanded, Stream: model.SwingLanded, Src: boss, Dst: f.Players[0], Amount: model.Some(100), Crushing: i < critCrush})
	}
	return f
}

// w3Config is the shipped rules with melee cells for encounter 7: a
// warrior avoids half the boss swings and takes a crit or crush on a fifth
// of the landed hits.
func w3Config(t *testing.T, cells ...cfg.MeleeCell) cfg.Config {
	t.Helper()
	c := config(t)
	if c.Scoring.TankSurvival == nil {
		t.Fatal("shipped rules lack tank_survival")
	}
	if cells == nil {
		cells = []cfg.MeleeCell{
			{EncounterID: 7, Profile: "WARRIOR.protection", Metric: "avoided", Median: .5, Kills: 20},
			{EncounterID: 7, Profile: "WARRIOR.protection", Metric: "crit_crush", Median: .2, Kills: 20},
		}
	}
	c.Melee = &cfg.MeleeBaseline{Schema: 1, Version: "2026-12-20.1", Cells: cells}
	return c
}

func w3Night(t *testing.T, c cfg.Config, on bool, fights ...model.Fight) []model.NightScore {
	t.Helper()
	n := score.NewNight(model.RunRaid, fights, nil, c)
	n.IncludeMeleeCells(on)
	for _, f := range fights {
		n.Fight(f, nil)
	}
	return n.Result()
}

func w3Mechanics(t *testing.T, ns []model.NightScore, p model.Actor, fight int) model.Part {
	t.Helper()
	for _, x := range playerScore(t, ns, p).Fights[fight].Parts {
		if x.Name == "mechanics" {
			return x
		}
	}
	t.Fatal("no mechanics part")
	return model.Part{}
}

// The release switch is off until the melee cells ship and the site reads
// the new measure names: flipping it is the release step.
func TestW3Night_ReleaseSwitchOff(t *testing.T) {
	if score.MeleeCellsReady {
		t.Fatal("MeleeCellsReady is on before the melee cells ship")
	}
}

// At the median on both measures: O/E = 1 on each, 70 points each. Deaths
// 100 at weight 50, avoided and crit+crush 70 at 10 each, avoidable not
// measured (no rule for encounter 7): (5000 + 700 + 700) / 70 = 91.4,
// coverage 70.
func TestW3Night_ScoresBothMeasures(t *testing.T) {
	f := w3Pull("a", 10, 10, 2)
	m := w3Mechanics(t, w3Night(t, w3Config(t), true, f), f.Players[0], 0)
	if m.Coverage != 70 || m.Tenths != model.Some(914) {
		t.Fatalf("mechanics coverage=%d tenths=%v, want 70/914", m.Coverage, m.Tenths)
	}
	for k, want := range map[string]int64{"measured.boss_avoided": 1, "points_tenths.boss_avoided": 700, "measured.boss_crit_crush": 1, "points_tenths.boss_crit_crush": 700} {
		if got, ok := m.Evidence.Counts[k]; !ok || got != want {
			t.Errorf("%s = %d (present %v), want %d", k, got, ok, want)
		}
	}
}

// TW3-14 and TW3-13: more avoided than expected scores above 70, more crits
// and crushes than expected below. Shrink k = (1 - p) / 0.2^2: avoided p =
// 10/20, k = 12.5, (12 + 12.5) / (10 + 12.5) = 1.0889, 78.9 points;
// crit+crush p = 1.6/8, k = 20, E/O = (1.6 + 20) / (2 + 20) = 0.9818, 67.5.
func TestW3Night_DirectionAndShrink(t *testing.T) {
	f := w3Pull("a", 12, 8, 2)
	m := w3Mechanics(t, w3Night(t, w3Config(t), true, f), f.Players[0], 0)
	if got := m.Evidence.Counts["points_tenths.boss_avoided"]; got != 789 {
		t.Errorf("avoided points %d, want 789", got)
	}
	if got := m.Evidence.Counts["points_tenths.boss_crit_crush"]; got != 675 {
		t.Errorf("crit+crush points %d, want 675", got)
	}
}

// TW3-1 night pooling: two pulls with different own rates carry the same
// night value; a held pull with no boss swing keeps the C1 mechanics.
func TestW3Night_SameNightValueOnEveryHeldPull(t *testing.T) {
	a, b, idle := w3Pull("a", 4, 16, 1), w3Pull("b", 16, 4, 3), w3Pull("c", 0, 0, 0)
	ns := w3Night(t, w3Config(t), true, a, b, idle)
	ma, mb := w3Mechanics(t, ns, a.Players[0], 0), w3Mechanics(t, ns, a.Players[0], 1)
	for _, k := range []string{"points_tenths.boss_avoided", "points_tenths.boss_crit_crush"} {
		if ma.Evidence.Counts[k] != mb.Evidence.Counts[k] {
			t.Errorf("%s: pull a %d, pull b %d", k, ma.Evidence.Counts[k], mb.Evidence.Counts[k])
		}
	}
	// Pooled: avoided 20 of 40 swings at E 20 (O/E 1), crit+crush 4 of 20 at
	// E 4 (O/E 1): 70 on both, though each pull alone is far from 1.
	if ma.Evidence.Counts["points_tenths.boss_avoided"] != 700 || ma.Evidence.Counts["points_tenths.boss_crit_crush"] != 700 {
		t.Errorf("pooled points %v", ma.Evidence.Counts)
	}
	if m := w3Mechanics(t, ns, a.Players[0], 2); m.Coverage != 62 || m.Tenths != model.Some(1000) {
		t.Errorf("pull without boss swings: coverage=%d tenths=%v, want C1 62/1000", m.Coverage, m.Tenths)
	}
}

// TW3-3 and TW3-12: with no usable cell anywhere (switch off, no snapshot,
// cells for another boss, a cell under min_cell_kills, a bear with only a
// warrior cell: TW3-4) the night is byte-identical to today's (C1 62.5 /
// 37.5); with the switch on, dps and healer rows never move (TW3-7).
func TestW3Night_NoCellIsToday(t *testing.T) {
	pulls := []model.Fight{w3Pull("a", 10, 10, 2), w3Pull("b", 6, 14, 5)}
	today := w3Night(t, config(t), false, pulls...)
	if m := w3Mechanics(t, today, pulls[0].Players[0], 0); m.Coverage != 62 || m.Tenths != model.Some(1000) {
		t.Fatalf("today tank mechanics %d/%v", m.Coverage, m.Tenths)
	}
	if _, ok := w3Mechanics(t, today, pulls[0].Players[0], 0).Evidence.Counts["measured.boss_avoided"]; ok {
		t.Fatal("today lists boss_avoided")
	}
	bear := make([]model.Fight, len(pulls))
	for i, f := range pulls {
		f.Specs = map[string]string{f.Players[0].ID: "DRUID.bear", f.Players[1].ID: "WARRIOR.fury", f.Players[2].ID: "PRIEST.holy"}
		bear[i] = f
	}
	thin := []cfg.MeleeCell{{EncounterID: 7, Profile: "WARRIOR.protection", Metric: "avoided", Median: .5, Kills: 14}, {EncounterID: 7, Profile: "WARRIOR.protection", Metric: "crit_crush", Median: .2, Kills: 14}}
	other := []cfg.MeleeCell{{EncounterID: 8, Profile: "WARRIOR.protection", Metric: "avoided", Median: .5, Kills: 20}, {EncounterID: 8, Profile: "WARRIOR.protection", Metric: "crit_crush", Median: .2, Kills: 20}}
	for name, got := range map[string][]model.NightScore{
		"switch off":     w3Night(t, w3Config(t), false, pulls...),
		"no snapshot":    w3Night(t, config(t), true, pulls...),
		"other boss":     w3Night(t, w3Config(t, other...), true, pulls...),
		"under 15 kills": w3Night(t, w3Config(t, thin...), true, pulls...),
	} {
		if !reflect.DeepEqual(got, today) {
			t.Errorf("%s: night differs from today", name)
		}
	}
	bearToday := w3Night(t, config(t), false, bear...)
	if got := w3Night(t, w3Config(t), true, bear...); !reflect.DeepEqual(got, bearToday) {
		t.Error("bear with a warrior cell only: night differs from today")
	}
	on := w3Night(t, w3Config(t), true, pulls...)
	for _, p := range pulls[0].Players[1:] {
		if !reflect.DeepEqual(playerScore(t, on, p), playerScore(t, today, p)) {
			t.Errorf("%s row moved", p.Name)
		}
	}
	if reflect.DeepEqual(playerScore(t, on, pulls[0].Players[0]), playerScore(t, today, pulls[0].Players[0])) {
		t.Error("tank row did not move with cells")
	}
	// the held rows still count: with every row left out the night has no value, it did not move
	if tank := playerScore(t, on, pulls[0].Players[0]); !tank.Tenths.Present || tank.Coverage == 0 {
		t.Errorf("tank night with cells counts no row: %v coverage %d", tank.Tenths, tank.Coverage)
	}
}

// One measure without a cell drops out and its weight is spread over the
// others (B+3): only crit+crush has a cell, so deaths, avoidable and crit+crush
// share 100 as 50:30:10, deaths 100 and crit+crush 70 measured: coverage
// (50 + 10) * 100 / 90 = 66, points (5000 + 700) / 60 = 95.0.
func TestW3Night_OneMissingMeasureRescales(t *testing.T) {
	f := w3Pull("a", 10, 10, 2)
	m := w3Mechanics(t, w3Night(t, w3Config(t, cfg.MeleeCell{EncounterID: 7, Profile: "WARRIOR.protection", Metric: "crit_crush", Median: .2, Kills: 20}), true, f), f.Players[0], 0)
	if m.Coverage != 66 || m.Tenths != model.Some(950) {
		t.Fatalf("mechanics coverage=%d tenths=%v, want 66/950", m.Coverage, m.Tenths)
	}
	if _, ok := m.Evidence.Counts["measured.boss_avoided"]; ok {
		t.Error("a measure without a cell is listed")
	}
}

// Result is stable: calling it twice gives the same night (a held row is
// added to the totals once, beside a row that was final at Fight).
func TestW3Night_ResultTwice(t *testing.T) {
	fights := []model.Fight{w3Pull("a", 12, 8, 2), w3Pull("b", 0, 0, 0)}
	n := score.NewNight(model.RunRaid, fights, nil, w3Config(t))
	n.IncludeMeleeCells(true)
	for _, f := range fights {
		n.Fight(f, nil)
	}
	first, err := json.Marshal(n.Result())
	if err != nil {
		t.Fatal(err)
	}
	second, _ := json.Marshal(n.Result())
	if string(first) != string(second) {
		t.Fatal("Result changed on a second call")
	}
}

// W3 is a raid rule: a dungeon run with the switch on and cells present is
// today's dungeon run.
func TestW3Night_DungeonUnchanged(t *testing.T) {
	f := w3Pull("a", 12, 8, 2)
	run := func(c cfg.Config, on bool) []model.NightScore {
		n := score.NewNight(model.RunDungeon, []model.Fight{f}, nil, c)
		n.IncludeMeleeCells(on)
		n.Fight(f, nil)
		return n.Result()
	}
	if !reflect.DeepEqual(run(w3Config(t), true), run(config(t), false)) {
		t.Fatal("dungeon night moved")
	}
}

// 16 Dec Feral ruling, in the night: a DRUID.feral tank holding boss melee
// is scored against the bear cell.
func TestW3Night_FeralTankUsesBearCell(t *testing.T) {
	f := w3Pull("a", 10, 10, 2)
	f.Specs[f.Players[0].ID] = "DRUID.feral"
	c := w3Config(t, cfg.MeleeCell{EncounterID: 7, Profile: "DRUID.bear", Metric: "avoided", Median: .5, Kills: 20}, cfg.MeleeCell{EncounterID: 7, Profile: "DRUID.bear", Metric: "crit_crush", Median: .2, Kills: 20})
	m := w3Mechanics(t, w3Night(t, c, true, f), f.Players[0], 0)
	if m.Evidence.Counts["points_tenths.boss_avoided"] != 700 || m.Evidence.Counts["points_tenths.boss_crit_crush"] != 700 {
		t.Fatalf("feral tank counts %v", m.Evidence.Counts)
	}
}

// The corpse mask (README "corpse"; cfg.CorpseHits, as avoidable_hits and
// measure_avoidable read it): a boss swing on the tank's corpse, landed or
// missed, before the resurrection that ends it, is no W3 roll. The lethal hit
// and a swing after the revival are. The tank dies at 125000 and is
// resurrected at 128000.
func TestW3Night_CorpseHitIsNoRoll(t *testing.T) {
	pull := func(extra ...model.Event) model.Fight {
		f := w3Pull("a", 10, 10, 2)
		tank, boss := f.Players[0], model.Actor{ID: f.BossUnits[0]}
		f.Events = append(f.Events, mt.At(125000).Dst(tank).Died(0).Build(), model.Event{TimeMs: 128000, Kind: model.Resurrect, Dst: tank})
		for _, e := range extra {
			e.Src, e.Dst = boss, tank
			f.Events = append(f.Events, e)
		}
		sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
		return f
	}
	landed := func(ms int64, crushing bool) model.Event {
		return model.Event{TimeMs: ms, Kind: model.Damage, Sub: model.SubSwingDamageLanded, Stream: model.SwingLanded, Amount: model.Some(100), Overkill: model.Some(100), Crushing: crushing}
	}
	dodge := func(ms int64) model.Event {
		return model.Event{TimeMs: ms, Kind: model.Missed, Sub: model.SubSwingMissed, MissType: "DODGE"}
	}
	mech := func(f model.Fight) model.Part {
		return w3Mechanics(t, w3Night(t, w3Config(t), true, f), f.Players[0], 0)
	}
	today := mech(pull())
	corpse := pull(landed(125002, true), dodge(125003))
	masked := 0
	for i := range cfg.CorpseHits(corpse.Events) {
		if corpse.Events[i].Src.ID == corpse.BossUnits[0] {
			masked++
		}
	}
	if masked != 2 {
		t.Fatalf("the corpse mask holds %d boss swings, want the 2 corpse lines", masked)
	}
	// boss_swings_taken is the older raw count (every boss swing landed on
	// him); W3 is what the mask governs: its points, the part and coverage.
	w3 := func(m model.Part) []int64 {
		c := m.Evidence.Counts
		return []int64{m.Tenths.V, int64(m.Coverage), c["measured.boss_avoided"], c["points_tenths.boss_avoided"], c["measured.boss_crit_crush"], c["points_tenths.boss_crit_crush"]}
	}
	if got := mech(corpse); !reflect.DeepEqual(w3(got), w3(today)) {
		t.Errorf("a confirmed corpse hit moved the tank's night: tenths, coverage, avoided, crit+crush %v, want %v", w3(got), w3(today))
	}
	if got := mech(pull(dodge(129000))); got.Evidence.Counts["points_tenths.boss_avoided"] == today.Evidence.Counts["points_tenths.boss_avoided"] {
		t.Errorf("a dodge after the revival is not counted: %v", got.Evidence.Counts)
	}
	if got := mech(pull(landed(124999, true))); got.Evidence.Counts["points_tenths.boss_crit_crush"] == today.Evidence.Counts["points_tenths.boss_crit_crush"] {
		t.Errorf("the lethal crushing hit is not counted: %v", got.Evidence.Counts)
	}
}

// A melee unit (encounter melee_units, 3489's 271308) is boss melee for W3;
// an add listed nowhere is not. Moving the same swings from the boss unit to
// a melee unit leaves the W3 values as they were.
func TestW3Night_MeleeUnitSwingsCount(t *testing.T) {
	onBoss := w3Pull("a", 10, 10, 2)
	moved := func(listed bool) model.Fight {
		f := w3Pull("a", 10, 10, 2)
		claw := mt.Creature("Synthetic Claw", 271308)
		f.Events = slices.Clone(f.Events)
		for i, e := range f.Events {
			if e.Src.ID == f.BossUnits[0] && e.Dst.ID == f.Players[0].ID {
				f.Events[i].Src = claw
			}
		}
		if listed {
			f.MeleeUnits = []string{claw.ID}
		}
		return f
	}
	w3 := func(m model.Part) []int64 {
		c := m.Evidence.Counts
		return []int64{m.Tenths.V, int64(m.Coverage), c["points_tenths.boss_avoided"], c["points_tenths.boss_crit_crush"]}
	}
	want := w3(w3Mechanics(t, w3Night(t, w3Config(t), true, onBoss), onBoss.Players[0], 0))
	if f := moved(true); !reflect.DeepEqual(w3(w3Mechanics(t, w3Night(t, w3Config(t), true, f), f.Players[0], 0)), want) {
		t.Errorf("melee-unit swings are not W3 boss melee")
	}
	if f := moved(false); w3Mechanics(t, w3Night(t, w3Config(t), true, f), f.Players[0], 0).Evidence.Counts["measured.boss_avoided"] != 0 {
		t.Errorf("an unlisted unit's swings count as boss melee")
	}
}
