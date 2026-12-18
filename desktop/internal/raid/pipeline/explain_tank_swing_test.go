package pipeline

import (
	"encoding/json"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Tank judging B (facts only, unscored): boss-unit melee at a tank becomes
// three Why lines pooled over the pulls W3 pools: his counted tank boss pulls
// with a melee cell for the measure (the avoided line over the avoided cells,
// the two hit lines over the crit+crush cells). Nothing here changes a score,
// a Next fix or a part's diagnostics.

var (
	swingTank = modeltest.Player("Alia-Stone-PvP-EU")
	swingBoss = modeltest.Creature("Ash Warden", 42)
	swingAdd  = modeltest.Creature("Ash Whelp", 43)
)

type swing struct {
	src      model.Actor
	dst      model.Actor
	miss     string // "" is a landed hit
	amount   int64
	absorbed int64
	blocked  uint32
	crit     bool
	crushing bool
	source   bool // the SWING_DAMAGE copy of a landed hit (never counted)
	spell    bool // a SPELL_MISSED line, not melee
}

func swingEvents(swings []swing) []model.Event {
	var out []model.Event
	for i, s := range swings {
		b := modeltest.At(int64(2000 + i)).Src(s.src).Dst(s.dst)
		if s.spell {
			out = append(out, b.Spell(9001, "Cleave").Miss(s.miss).Sub(model.SubSpellMissed).Build())
			continue
		}
		if s.miss != "" {
			out = append(out, b.Miss(s.miss).Sub(model.SubSwingMissed).Build())
			continue
		}
		b.Damage(s.amount, -1).Blocked(s.blocked)
		if s.crushing {
			b.Crushing()
		}
		e := b.Build()
		e.Absorbed, e.Crit = model.Some(s.absorbed), s.crit
		if s.source {
			e.Stream, e.Sub = model.SwingSource, model.SubSwingDamage
		} else {
			e.Stream, e.Sub = model.SwingLanded, model.SubSwingDamageLanded
		}
		out = append(out, e)
	}
	return out
}

// swingInput is a tank night over the given pulls (fight id -> swings); role
// is his row role on every pull.
func swingInput(t *testing.T, nightRole, rowRole string, pulls map[string][]swing) ExplainInput {
	t.Helper()
	in := ExplainInput{Fights: map[string]model.Fight{}, Config: testConfig(t), RunKind: model.RunRaid}
	ids := make([]string, 0, len(pulls))
	for id := range pulls {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		f := explainFight(id, true)
		f.Players = []model.Actor{swingTank}
		f.BossUnits = []string{swingBoss.ID}
		f.Roles = map[string]string{swingTank.ID: rowRole}
		f.Specs = map[string]string{swingTank.ID: "WARRIOR.protection"}
		f.Events = swingEvents(pulls[id])
		in.Fights[id] = f
		in.Night.Fights = append(in.Night.Fights, model.FightScore{FightID: id, PlayerID: swingTank.ID, Role: rowRole, Tenths: model.Some(1000), Coverage: 100,
			Parts: []model.Part{part("mechanics", 1000, counts("owned_deaths", 0, "measured.deaths", 1, "points_tenths.deaths", 1000))}})
	}
	in.Night.PlayerID, in.Night.Tenths, in.Night.Coverage = swingTank.ID, model.Some(1000), 100
	in.Summary = score.NightSummary{Role: nightRole, Parts: map[string]*big.Rat{"mechanics": rat(1000)}}
	// The switch on and both melee cells for the two encounters these tests
	// pull, so W3 pools every tank boss pull here.
	in.MeleeCells = true
	return withCells(t, in, map[int64][]string{3062: {"avoided", "crit_crush"}, 3489: {"avoided", "crit_crush"}})
}

// withCells lays synthetic melee cells (WARRIOR.protection, 20 kills) on the
// input's rules: encounter -> metrics; nil cells is a config with none.
func withCells(t *testing.T, in ExplainInput, cells map[int64][]string) ExplainInput {
	t.Helper()
	base := testConfig(t)
	in.Config = base
	if cells == nil {
		return in
	}
	type cell struct {
		EncounterID int64   `json:"encounterId"`
		Profile     string  `json:"profile"`
		Metric      string  `json:"metric"`
		Median      float64 `json:"median"`
		Kills       int64   `json:"kills"`
	}
	list := []cell{}
	ids := make([]int64, 0, len(cells))
	for id := range cells {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		for _, m := range cells[id] {
			list = append(list, cell{id, "WARRIOR.protection", m, .3, 20})
		}
	}
	raw, err := json.Marshal(map[string]any{"schema": 1, "version": "2026-01-01.1",
		"source": map[string]string{"name": "Synthetic cells", "url": "https://example.invalid/melee", "fetchedUtc": "2026-01-01"}, "cells": list})
	if err != nil {
		t.Fatal(err)
	}
	c, err := base.WithMelee(raw)
	if err != nil {
		t.Fatal(err)
	}
	in.Config = *c
	return in
}

// explainStored explains the input as the page does: the swing facts are
// counted per pull from each fight's events (AvoidTally.Add), as the builder
// counts them while a pull still holds its events, and the Why reads only
// those counts.
func explainStored(in ExplainInput) (why, next []string) {
	var tally AvoidTally
	for _, f := range in.Fights {
		tally.Add(f, in.Config)
	}
	in.Swings = tally.Swings
	return ExplainPlayer(in)
}

func tankLines(why []string) []string {
	var out []string
	for _, l := range why {
		if low := strings.ToLower(l); strings.Contains(low, "boss swings") || strings.Contains(low, "boss hits") {
			out = append(out, l)
		}
	}
	return out
}

func repeat(n int, s swing) []swing {
	out := make([]swing, n)
	for i := range out {
		out[i] = s
	}
	return out
}

func concat(parts ...[]swing) []swing {
	var out []swing
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// TB2 + TB6: exact counts, the avoided split, crits and crushing, and the
// average hit before absorbs and blocks, pooled over two pulls.
func TestTankSwingWhyLines(t *testing.T) {
	hit := swing{src: swingBoss, dst: swingTank, amount: 100}
	pull1 := concat(
		repeat(4, swing{src: swingBoss, dst: swingTank, miss: "DODGE"}),
		repeat(3, swing{src: swingBoss, dst: swingTank, miss: "PARRY"}),
		repeat(2, swing{src: swingBoss, dst: swingTank, miss: "MISS"}),
		repeat(1, swing{src: swingBoss, dst: swingTank, miss: "BLOCK"}),
		// A fully absorbed swing is a swing, never an avoided one.
		repeat(2, swing{src: swingBoss, dst: swingTank, miss: "ABSORB"}),
		repeat(5, hit),
		repeat(5, swing{src: swingBoss, dst: swingTank, amount: 100, source: true}), // SWING_DAMAGE copies
		[]swing{{src: swingBoss, dst: swingTank, amount: 150, absorbed: 30, blocked: 20, crit: true}},
		[]swing{{src: swingBoss, dst: swingTank, amount: 80, blocked: 40, crushing: true}},
	)
	pull2 := concat(
		repeat(2, swing{src: swingBoss, dst: swingTank, miss: "DODGE"}),
		repeat(10, hit),
		[]swing{{src: swingBoss, dst: swingTank, amount: 120, crushing: true}},
		// Boss spells are not swings: a dodged spell never counts.
		[]swing{{src: swingBoss, dst: swingTank, miss: "DODGE", spell: true}},
		// Add melee never counts (boss units only), avoided or landed.
		repeat(9, swing{src: swingAdd, dst: swingTank, miss: "PARRY"}),
		repeat(9, swing{src: swingAdd, dst: swingTank, amount: 999, crit: true, crushing: true, blocked: 9}),
	)
	why, next := explainStored(swingInput(t, "tank", "tank", map[string][]swing{"f1": pull1, "f2": pull2}))
	// swings: avoided 12 (dodge 6, parry 3, miss 2, block 1) + absorb 2 + landed 18 = 32
	// landed: 15 x 100 + (150+30+20) + (80+40) + 120 = 1940 -> 107.8 -> 108
	want := []string{
		"Avoided 12 of 32 boss swings (37.5%): dodge 6, parry 3, miss 2, block 1",
		"1 crit and 2 crushing blows from 18 boss hits",
		"Boss hits averaged 108 damage before absorbs and blocks; 2 of 18 partly blocked",
	}
	if got := tankLines(why); !slices.Equal(got, want) {
		t.Fatalf("why = %q\nwant %q", got, want)
	}
	if len(next) != 0 {
		t.Fatalf("facts are unscored and feed no fix: next = %q", next)
	}
}

// TB3: boss swings at a non-tank row, or a non-tank night, give no line.
func TestTankSwingWhyTankRowsOnly(t *testing.T) {
	pull := concat(repeat(3, swing{src: swingBoss, dst: swingTank, miss: "DODGE"}), repeat(3, swing{src: swingBoss, dst: swingTank, amount: 100}))
	for _, c := range []struct{ night, row string }{{"dps", "dps"}, {"healer", "healer"}, {"tank", "dps"}} {
		why, _ := explainStored(swingInput(t, c.night, c.row, map[string][]swing{"f1": pull}))
		if got := tankLines(why); len(got) != 0 {
			t.Fatalf("night %s row %s: why = %q", c.night, c.row, got)
		}
	}
	// Control: the same pull on a tank row gives the lines.
	why, _ := explainStored(swingInput(t, "tank", "tank", map[string][]swing{"f1": pull}))
	if got := tankLines(why); len(got) != 3 {
		t.Fatalf("control: why = %q", got)
	}
}

// Zero facts render honestly; no landed hit leaves out the two hit lines,
// and no boss swing at all leaves out every line (no placeholder).
func TestTankSwingWhyEdges(t *testing.T) {
	why, _ := explainStored(swingInput(t, "tank", "tank", map[string][]swing{"f1": repeat(4, swing{src: swingBoss, dst: swingTank, amount: 50})}))
	want := []string{"Avoided 0 of 4 boss swings (0.0%)", "0 crits and 0 crushing blows from 4 boss hits", "Boss hits averaged 50 damage before absorbs and blocks"}
	if got := tankLines(why); !slices.Equal(got, want) {
		t.Fatalf("all landed: why = %q", got)
	}
	why, _ = explainStored(swingInput(t, "tank", "tank", map[string][]swing{"f1": repeat(4, swing{src: swingBoss, dst: swingTank, miss: "PARRY"})}))
	if got := tankLines(why); !slices.Equal(got, []string{"Avoided 4 of 4 boss swings (100.0%): parry 4"}) {
		t.Fatalf("all avoided: why = %q", got)
	}
	why, _ = explainStored(swingInput(t, "tank", "tank", map[string][]swing{"f1": repeat(4, swing{src: swingAdd, dst: swingTank, amount: 50})}))
	if got := tankLines(why); len(got) != 0 {
		t.Fatalf("no boss swing: why = %q", got)
	}
}

// Only counted pulls feed the facts: a tank row the night left out (no
// score, so not in the score's contributing set) adds nothing.
func TestTankSwingWhyCountedPullsOnly(t *testing.T) {
	in := swingInput(t, "tank", "tank", map[string][]swing{
		"f1": repeat(4, swing{src: swingBoss, dst: swingTank, amount: 50}),
		"f2": repeat(6, swing{src: swingBoss, dst: swingTank, miss: "DODGE"}),
	})
	in.Night.Fights[1].Tenths, in.Night.Fights[1].Parts = model.Opt{}, []model.Part{{Name: "mechanics"}}
	if counted, _ := countedFights(in); counted["f1"] == nil || counted["f2"] != nil {
		t.Fatalf("fixture: counted = %v", counted)
	}
	why, _ := explainStored(in)
	if got := tankLines(why); len(got) == 0 || got[0] != "Avoided 0 of 4 boss swings (0.0%)" {
		t.Fatalf("why = %q", got)
	}
}

// The lines pool exactly the pulls W3 pools: a counted tank boss pull with
// no melee cell for his profile is left out, the avoided line reads the
// avoided cells and the two hit lines the crit+crush cells. f1 has both
// cells, f2 none, f3 only an avoided cell. W3 avoided: f1 + f3, 3 of 6
// swings; W3 crit+crush: f1, 0 of 2 hits. Pooling every pull would say
// 11 of 22 and 8 crits and 1 crushing blow from 11 hits.
func TestTankSwingWhyW3PullSet(t *testing.T) {
	in := swingInput(t, "tank", "tank", map[string][]swing{
		"f1": concat(repeat(2, swing{src: swingBoss, dst: swingTank, miss: "DODGE"}), repeat(2, swing{src: swingBoss, dst: swingTank, amount: 100})),
		"f2": concat(repeat(8, swing{src: swingBoss, dst: swingTank, miss: "DODGE"}), repeat(8, swing{src: swingBoss, dst: swingTank, amount: 200, crit: true})),
		"f3": {{src: swingBoss, dst: swingTank, miss: "PARRY"}, {src: swingBoss, dst: swingTank, amount: 300, crushing: true}},
	})
	for id, enc := range map[string]int64{"f2": 3063, "f3": 3064} {
		f := in.Fights[id]
		f.EncounterID = enc
		in.Fights[id] = f
	}
	in = withCells(t, in, map[int64][]string{3062: {"avoided", "crit_crush"}, 3064: {"avoided"}})
	if counted, _ := countedFights(in); len(counted) != 3 {
		t.Fatalf("fixture: counted = %v", counted)
	}
	why, _ := explainStored(in)
	want := []string{
		"Avoided 3 of 6 boss swings (50.0%): dodge 2, parry 1",
		"0 crits and 0 crushing blows from 2 boss hits",
		"Boss hits averaged 100 damage before absorbs and blocks",
	}
	if got := tankLines(why); !slices.Equal(got, want) {
		t.Fatalf("why = %q\nwant %q", got, want)
	}
	// No cell at all: W3 pools nothing, so no line.
	why, _ = explainStored(withCells(t, in, nil))
	if got := tankLines(why); len(got) != 0 {
		t.Fatalf("no cells: why = %q", got)
	}
}

// A pull with only the crit+crush cell feeds the hit lines and not the
// avoided line: f1 has both cells, f2 only crit+crush. Avoided: f1, 2 of 4;
// hits: f1 + f2, 1 crit from 3 hits averaging (100 + 100 + 400) / 3 = 200.
func TestTankSwingWhyCritCellOnly(t *testing.T) {
	in := swingInput(t, "tank", "tank", map[string][]swing{
		"f1": concat(repeat(2, swing{src: swingBoss, dst: swingTank, miss: "DODGE"}), repeat(2, swing{src: swingBoss, dst: swingTank, amount: 100})),
		"f2": {{src: swingBoss, dst: swingTank, miss: "PARRY"}, {src: swingBoss, dst: swingTank, amount: 400, crit: true}},
	})
	f := in.Fights["f2"]
	f.EncounterID = 3065
	in.Fights["f2"] = f
	in = withCells(t, in, map[int64][]string{3062: {"avoided", "crit_crush"}, 3065: {"crit_crush"}})
	why, _ := explainStored(in)
	want := []string{
		"Avoided 2 of 4 boss swings (50.0%): dodge 2",
		"1 crit and 0 crushing blows from 3 boss hits",
		"Boss hits averaged 200 damage before absorbs and blocks",
	}
	if got := tankLines(why); !slices.Equal(got, want) {
		t.Fatalf("why = %q\nwant %q", got, want)
	}
}

// The W3 switch off (the producers' MeleeCellsReady, the input's zero value)
// pools nothing even when melee cells are loaded, so the Why shows no swing
// line.
func TestTankSwingWhyHiddenWhileW3Off(t *testing.T) {
	in := swingInput(t, "tank", "tank", map[string][]swing{"f1": concat(repeat(2, swing{src: swingBoss, dst: swingTank, miss: "DODGE"}), repeat(2, swing{src: swingBoss, dst: swingTank, amount: 100}))})
	if _, ok := in.Config.MeleeCell(3062, "WARRIOR.protection", "avoided"); !ok {
		t.Fatal("fixture: no melee cell")
	}
	off := ExplainInput{Night: in.Night, Summary: in.Summary, Fights: in.Fights, Config: in.Config, RunKind: in.RunKind}
	why, _ := explainStored(off)
	if got := tankLines(why); len(got) != 0 {
		t.Fatalf("switch off with cells: why = %q", got)
	}
	// Switch on, same cells: W3 pools the pull, 2 of 4 swings and 2 hits.
	off.MeleeCells = true
	why, _ = explainStored(off)
	want := []string{"Avoided 2 of 4 boss swings (50.0%): dodge 2", "0 crits and 0 crushing blows from 2 boss hits", "Boss hits averaged 100 damage before absorbs and blocks"}
	if got := tankLines(why); !slices.Equal(got, want) {
		t.Fatalf("switch on with cells: why = %q\nwant %q", got, want)
	}
}
