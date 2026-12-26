package score_test

import (
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestForeverBossDeathWindow(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		death, duration               int64
		vehicle                       bool
		wantTotal, wantMs, wantPoints int64
	}{
		{"after end 18ms", 160018, 60000, false, 13000, 60018, -1},
		{"at tail limit", 161000, 60000, false, 13000, 61000, -1},
		{"beyond tail limit", 161001, 60000, false, 10000, 60000, -1},
		{"after end 1500ms", 161500, 60000, false, 10000, 60000, -1},
		{"before end 18ms", 159982, 60000, false, 13000, 59982, -1},
		{"before end", 150000, 60000, false, 13000, 50000, 1000},
		{"server duration 40s death 50s", 150000, 40000, false, 13000, 50000, 1000},
		{"vehicle death", 150000, 40000, true, 13000, 50000, 1000},
		{"no death uses server duration", 0, 40000, false, 10000, 40000, 950},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := foreverConfig(t)
			f := fixture("dps")
			f.EncounterID, f.DurationMs = 3062, model.Some(tc.duration)
			p := f.Players[0]
			boss := mt.Creature("Training Colossus", 42)
			if tc.vehicle {
				boss.ID = "Vehicle-0-0-0-0-42-0000000001"
			}
			f.Specs = map[string]string{p.ID: "WARRIOR.fury"}
			start, end := mt.Encounter(model.Encounter{ID: f.EncounterID, Success: model.Some(1), FightMs: f.DurationMs}, f.StartMs, f.EndMs)
			f.Events = []model.Event{start, mt.At(110000).Src(p).Dst(boss).Damage(10000, 0).Build(), end}
			if tc.death != 0 {
				f.Events = append(f.Events,
					mt.At(tc.death-1).Src(p).Dst(boss).Damage(3000, 0).Build(),
					mt.At(tc.death).Dst(boss).Died(0).Build(),
					mt.At(tc.death).Src(p).Dst(boss).Damage(9000, 0).Build()) // after death LINE
			} else {
				f.Events = append(f.Events, mt.At(150000).Src(p).Dst(boss).Damage(3000, 0).Build())
			}
			got := score.Score([]model.Fight{f}, nil, nil, c)
			if len(got) != 1 || len(got[0].Fights) != 1 {
				t.Fatalf("missing scored row: %+v", got)
			}
			out := part(t, got[0], "output")
			if out.Baseline != "external:forever-logs:2026-01-02" || out.Evidence.Counts["compared_total"] != tc.wantTotal || out.Evidence.Counts["compared_ms"] != tc.wantMs {
				t.Fatalf("death window: %+v", out)
			}
			if tc.wantPoints >= 0 && out.Tenths != model.Some(tc.wantPoints) {
				t.Fatalf("wrong compared value: %+v", out)
			}
		})
	}
}

func TestForeverOnlyConfirmedKills(t *testing.T) {
	for _, tc := range []struct {
		name         string
		success      model.Opt
		duration     int64
		wantExternal bool
	}{
		{"short wipe", model.Some(0), 1206, false},
		{"full wipe", model.Some(0), 60000, false},
		{"unknown outcome", model.Opt{}, 60000, false},
		{"kill", model.Some(1), 60000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := tankCellConfig(t)
			f := fixture("dps", "dps", "tank")
			f.EncounterID, f.Success, f.DurationMs = 3062, tc.success, model.Some(tc.duration)
			f.EndMs = f.StartMs + tc.duration
			f.Specs = map[string]string{}
			start, end := mt.Encounter(model.Encounter{ID: f.EncounterID, Success: f.Success, FightMs: f.DurationMs}, f.StartMs, f.EndMs)
			f.Events = []model.Event{start, end}
			boss := mt.Creature("Training Colossus", 42)
			for i, p := range f.Players {
				f.Specs[p.ID] = map[string]string{"dps": "WARRIOR.fury", "tank": "WARRIOR.protection"}[f.Roles[p.ID]]
				f.Events = append(f.Events, model.Event{TimeMs: f.StartMs + 100, Kind: model.CastSuccess, Src: p})
				if i != 0 { // observed zero damage, not an unobserved player
					f.Events = append(f.Events, mt.At(f.StartMs+200).Src(p).Dst(boss).Damage(800, 0).Build())
				}
			}
			got := score.Score([]model.Fight{f}, nil, nil, c)
			c.Forever = nil
			legacy := score.Score([]model.Fight{f}, nil, nil, c)
			if len(got) != 3 || len(legacy) != 3 {
				t.Fatalf("expected all three score rows: %d / %d", len(got), len(legacy))
			}
			if !tc.wantExternal {
				if !reflect.DeepEqual(got, legacy) {
					t.Fatal("non-kill changed role-baseline scores or warnings")
				}
				if part(t, got[0], "output").Baseline != "role" {
					t.Fatal("wipe control never reached measured role output")
				}
				return
			}
			for i, n := range got {
				out := part(t, n, "output")
				if out.Baseline != "external:forever-logs:2026-01-02" || !out.Tenths.Present || slices.Contains(n.Fights[0].Flags, "uncalibratedSpec") {
					t.Fatalf("confirmed kill did not apply cell: %+v", out)
				}
				if !reflect.DeepEqual(n.Fights[0].Parts[1:], legacy[i].Fights[0].Parts[1:]) {
					t.Fatal("external baseline changed non-output parts")
				}
			}
		})
	}
}

func TestForeverEmptyComparedSpanFallsBack(t *testing.T) {
	c := foreverConfig(t)
	f := fixture("dps", "dps")
	f.EncounterID = 3062
	f.Specs = map[string]string{f.Players[0].ID: "WARRIOR.fury"}
	f.Events = append(f.Events, mt.At(f.StartMs).Dst(mt.Creature("Training Colossus", 42)).Died(0).Build())
	got := score.Score([]model.Fight{f}, nil, nil, c)
	c.Forever = nil
	if !reflect.DeepEqual(got, score.Score([]model.Fight{f}, nil, nil, c)) {
		t.Fatal("zero-span comparison must preserve role scoring")
	}
}

func TestForeverDamageNeedsTarget(t *testing.T) {
	c := foreverConfig(t)
	f := fixture("dps")
	f.EncounterID = 3062
	p := f.Players[0]
	f.Specs = map[string]string{p.ID: "WARRIOR.fury"}
	f.Events = append(f.Events, mt.At(120000).Src(p).Damage(9000, 0).Build())
	out := part(t, score.Score([]model.Fight{f}, nil, nil, c)[0], "output")
	if out.Evidence.Counts["compared_total"] != 6000 {
		t.Fatalf("unproved target counted: %+v", out)
	}
}

func TestForeverScoreValidation(t *testing.T) {
	valid := model.Part{Name: "output", Tenths: model.Some(700), Coverage: 100,
		Baseline: "external:forever-logs:2026-01-02", BaselineEntries: model.Some(15),
		Evidence: model.Evidence{Text: "Measured.", Counts: map[string]int64{}}}
	for _, tc := range []struct {
		name   string
		change func(*model.Part)
		bad    bool
	}{
		{"external output", func(p *model.Part) {}, false},
		{"one entry", func(p *model.Part) { p.BaselineEntries = model.Some(1) }, false},
		{"missing entries", func(p *model.Part) { p.BaselineEntries = model.Opt{} }, true},
		{"zero entries", func(p *model.Part) { p.BaselineEntries = model.Some(0) }, true},
		{"negative entries", func(p *model.Part) { p.BaselineEntries = model.Some(-1) }, true},
		{"role with entries", func(p *model.Part) { p.Baseline = "role" }, true},
		{"role without entries", func(p *model.Part) { p.Baseline = "role"; p.BaselineEntries = model.Opt{} }, false},
		{"activity", func(p *model.Part) { p.Name = "activity" }, true},
		{"mechanics", func(p *model.Part) { p.Name = "mechanics" }, true},
		{"utility", func(p *model.Part) { p.Name = "utility" }, true},
		{"preparation", func(p *model.Part) { p.Name = "preparation" }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := valid
			tc.change(&p)
			if err := score.ValidatePart(p); (err != nil) != tc.bad {
				t.Fatalf("part validation: %v, want bad=%v", err, tc.bad)
			}
			rows := []model.NightScore{{Fights: []model.FightScore{{Parts: []model.Part{p}}}}}
			if err := score.Validate(rows); (err != nil) != tc.bad {
				t.Fatalf("score validation: %v, want bad=%v", err, tc.bad)
			}
		})
	}
}

// The site refuses a whole night over one count past 2^53-1. The score still
// uses the exact median.
func TestForeverMedianEvidenceStaysSafe(t *testing.T) {
	const limit = int64(1)<<53 - 1
	for _, tc := range []struct {
		name             string
		median           float64
		num, den, points int64
	}{
		{"ordinary", 200, 200, 1, 0},
		{"fraction", .125, 1, 8, 1000},
		{"long decimals", 123.45678901234567, 123456789, 1000000, 434},
		{"largest exact", float64(limit), limit, 1, 0},
		{"past the limit", 9e18, limit, 1000000, 0},
		{"tiny", 1e-30, 1, 1000000, 1000},
		{"largest float", math.MaxFloat64, limit, 1000000, 0},
		{"smallest float", math.SmallestNonzeroFloat64, 1, 1000000, 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := foreverConfig(t)
			c.Forever.Cells[0].Median = tc.median
			f := fixture("dps")
			f.EncounterID = 3062
			f.Specs = map[string]string{f.Players[0].ID: "WARRIOR.fury"}
			got := score.Score([]model.Fight{f}, nil, nil, c)
			if len(got) != 1 || len(got[0].Fights) != 1 {
				t.Fatalf("missing scored row: %+v", got)
			}
			out := part(t, got[0], "output")
			counts := out.Evidence.Counts
			if counts["baseline_median_num"] != tc.num || counts["baseline_median_den"] != tc.den || out.Tenths != model.Some(tc.points) {
				t.Fatalf("unsafe evidence or changed exact scoring: %+v", out)
			}
			for _, p := range got[0].Fights[0].Parts {
				for key, v := range p.Evidence.Counts {
					if v > limit {
						t.Errorf("%s: %s = %d", p.Name, key, v)
					}
				}
			}
		})
	}
}

func TestForeverDeathIsFightLocal(t *testing.T) {
	c := foreverConfig(t)
	f := fixture("dps")
	f.EncounterID, f.DurationMs = 3062, model.Some(40000)
	p := f.Players[0]
	f.Specs = map[string]string{p.ID: "WARRIOR.fury"}
	other := f
	other.ID = "other-attempt"
	other.Events = append(append([]model.Event(nil), f.Events...), mt.At(150000).Dst(mt.Creature("Training Colossus", 42)).Died(0).Build())
	got := score.Score([]model.Fight{f, other}, nil, nil, c)
	if len(got) != 1 || len(got[0].Fights) != 2 {
		t.Fatalf("missing attempts: %+v", got)
	}
	for _, row := range got[0].Fights {
		want := int64(40000)
		if row.FightID == other.ID {
			want = 50000
		}
		for _, out := range row.Parts {
			if out.Name == "output" && out.Evidence.Counts["compared_ms"] != want {
				t.Fatalf("death crossed fight boundary: %+v", row)
			}
		}
	}
}

func TestForeverComparedTotalSaturates(t *testing.T) {
	for _, tc := range []struct {
		name, role, spec string
		hits             []int64
		saturated        bool
	}{
		// The fixture already credits the dps 6000 damage on the boss.
		{"dps exact max", "dps", "WARRIOR.fury", []int64{math.MaxInt64 - 6000}, false},
		{"dps one over max", "dps", "WARRIOR.fury", []int64{math.MaxInt64 - 6000, 1}, true},
		{"dps two max hits", "dps", "WARRIOR.fury", []int64{math.MaxInt64, math.MaxInt64}, true},
		{"hps exact max", "healer", "PRIEST.holy", []int64{math.MaxInt64}, false},
		{"hps two max heals", "healer", "PRIEST.holy", []int64{math.MaxInt64, math.MaxInt64}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := foreverConfig(t)
			f := fixture(tc.role, tc.role)
			f.EncounterID = 3062
			p := f.Players[0]
			f.Specs = map[string]string{p.ID: tc.spec}
			boss := mt.Creature("Training Colossus", 42)
			for i, v := range tc.hits {
				at := int64(120000 + i)
				if tc.role == "healer" {
					f.Events = append(f.Events, mt.At(at).Src(p).Dst(f.Players[1]).Heal(v, 0).Build())
				} else {
					f.Events = append(f.Events, mt.At(at).Src(p).Dst(boss).Damage(v, 0).Build())
				}
			}
			var out model.Part
			for _, n := range score.Score([]model.Fight{f}, nil, nil, c) {
				if n.PlayerID == p.ID {
					out = part(t, n, "output")
				}
			}
			counts := out.Evidence.Counts
			if out.Baseline != "external:forever-logs:2026-01-02" || !out.Tenths.Present || counts["compared_total"] != math.MaxInt64 || counts["compared_ms"] != 60000 {
				t.Fatalf("compared total wrapped or lost the cell: %+v", out)
			}
			if v, ok := counts["compared_total_saturated"]; ok != tc.saturated || ok && v != 1 {
				t.Fatalf("missing or false saturation marker: %+v", counts)
			}
		})
	}
}

func TestForeverDeathSearchLowerBound(t *testing.T) {
	for _, tc := range []struct {
		name      string
		death     int64
		wantMs    int64
		wantTotal int64
	}{
		{"pre-start death only", 0, 40000, 6000},
		{"pre-start death then real death", 150000, 50000, 6000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := foreverConfig(t)
			f := fixture("dps")
			f.EncounterID, f.DurationMs = 3062, model.Some(40000)
			p := f.Players[0]
			f.Specs = map[string]string{p.ID: "WARRIOR.fury"}
			boss := mt.Creature("Training Colossus", 42)
			// Out-of-order lines before the pull: neither the death nor the hit is this fight's.
			f.Events = append(f.Events,
				mt.At(f.StartMs-1000).Src(p).Dst(boss).Damage(5000, 0).Build(),
				mt.At(f.StartMs-500).Dst(boss).Died(0).Build())
			if tc.death != 0 {
				f.Events = append(f.Events, mt.At(tc.death).Dst(boss).Died(0).Build())
			}
			got := score.Score([]model.Fight{f}, nil, nil, c)
			if len(got) != 1 || len(got[0].Fights) != 1 {
				t.Fatalf("missing scored row: %+v", got)
			}
			out := part(t, got[0], "output")
			if out.Baseline != "external:forever-logs:2026-01-02" || out.Evidence.Counts["compared_ms"] != tc.wantMs || out.Evidence.Counts["compared_total"] != tc.wantTotal {
				t.Fatalf("death search accepted a line before the fight start: %+v", out)
			}
		})
	}
}
