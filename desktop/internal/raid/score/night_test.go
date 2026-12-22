package score_test

import (
	"encoding/json"
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The coverage table in docs/raid/NIGHT-FILE.md must equal these computed
// values, row for row.
func TestCorrectedCoverageTable(t *testing.T) {
	cases := []struct {
		label         string
		roles         []string
		with, without int
	}{{"Two or more DPS", []string{"dps", "dps"}, 90, 84}, {"Two or more healers", []string{"healer", "healer"}, 89, 82}, {"Lone healer", []string{"healer"}, 78, 66}, {"Two or more tanks", []string{"tank", "tank"}, 78, 71}, {"Lone tank", []string{"tank"}, 63, 51}}
	raw, err := os.ReadFile("../../../../docs/raid/NIGHT-FILE.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	start, end := strings.Index(doc, "<!-- coverage-table:start -->"), strings.Index(doc, "<!-- coverage-table:end -->")
	if start < 0 || end < start || strings.Count(doc, "<!-- coverage-table:start -->") != 1 {
		t.Fatal("NIGHT-FILE.md coverage table markers missing")
	}
	var rows []string
	for _, line := range strings.Split(doc[start:end], "\n")[1:] {
		if line = strings.TrimRight(line, "\r"); strings.HasPrefix(line, "|") {
			rows = append(rows, line)
		}
	}
	want := []string{"| Night | With prep | Without prep |", "|---|---|---|"}
	for _, tc := range cases {
		want = append(want, fmt.Sprintf("| %s | 0.%02d | 0.%02d |", tc.label, tc.with, tc.without))
	}
	if !slices.Equal(rows, want) {
		t.Fatalf("NIGHT-FILE.md coverage table differs from computed values:\n got %q\nwant %q", rows, want)
	}
	for _, tc := range cases {
		f := fixture(tc.roles...)
		var reports []model.PrepReport
		for _, a := range f.Players {
			reports = append(reports, stock(a))
			if f.Roles[a.ID] == "healer" {
				f.Events = append(f.Events, model.Event{TimeMs: 120000, InfoUnit: a.ID, HP: model.Some(40), HPMax: model.Some(100)}, mt.At(121000).Src(a).Dst(a).Heal(100, 0).Build())
			}
		}
		for _, prep := range []bool{false, true} {
			rs := reports
			want := tc.with
			if !prep {
				rs = nil
				want = tc.without
			}
			for _, n := range score.Score([]model.Fight{f}, nil, rs, activity1104(lowHealthConfig(t))) {
				if n.Coverage != want || !n.Tenths.Present || n.Rank.Present != (want >= 60 && tc.label != "Lone tank") { // a lone tank stays unranked by the lone-tank guard (R3)
					t.Fatalf("roles=%v prep=%v want=%d got=%+v", tc.roles, prep, want, n)
				}
			}
		}
	}
}
func TestRanksAndThresholds(t *testing.T) {
	// Configured-but-unavailable utility retains these original edge cases.
	c := enchantWeightOnUsed(config(t))
	c.Scoring.MeasureWeights["utility"] = map[string]float64{"future": 100}
	f := fixture("tank", "tank", "dps", "dps", "dps")
	var reports []model.PrepReport
	for _, a := range f.Players {
		reports = append(reports, stock(a))
	}
	ds := []model.Death{mt.DeathOf(f.Players[4], f.ID, 100000, model.CauseAvoidable).Owner(model.OwnerPlayer, f.Players[4].Name).Build()}
	ns := score.Score([]model.Fight{f}, ds, reports, c)
	for i, a := range f.Players {
		n := playerScore(t, ns, a)
		if i < 2 {
			if n.Coverage != 56 || !n.Tenths.Present || n.Rank.Present {
				t.Fatalf("provisional tank %+v", n)
			}
		} else {
			want := int64(1)
			if i == 4 {
				want = 3
			}
			if n.Rank != model.Some(want) {
				t.Fatalf("rank %+v", n)
			}
		}
	}
	// A lone tank measures deaths only: mechanics coverage .625 (1.9.11
	// C1) over a denominator without output and activity (C2, 100-30), so
	// 16*.625/70 sits under .15 and 16.8*.625/70 = .15 on it.
	c.Scoring.Weights.Tank.Mechanics = 16
	c.Scoring.Weights.Tank.Utility = 44
	lone := fixture("tank")
	n := score.Score([]model.Fight{lone}, nil, nil, c)[0]
	if n.Coverage != 14 || n.Tenths.Present || n.Rank.Present {
		t.Fatalf("under .15 %+v", n)
	}
	c.Scoring.Weights.Tank.Mechanics = 16.8
	c.Scoring.Weights.Tank.Utility = 43.2
	n = score.Score([]model.Fight{lone}, nil, nil, c)[0]
	if n.Coverage != 15 || !n.Tenths.Present || n.Rank.Present {
		t.Fatalf("at .15 %+v", n)
	}
	c = enchantWeightOnUsed(config(t))
	c.Scoring.MeasureWeights["utility"] = map[string]float64{"future": 100}
	c.Scoring.Confidence.MinCoverage = .56875 // 10+20+35*.625+5 of 100 (1.9.11 C1)
	ns = score.Score([]model.Fight{f}, nil, reports, c)
	if !playerScore(t, ns, f.Players[0]).Rank.Present {
		t.Fatal("normal boundary excluded")
	}
}
func TestNightWeightsAndConfidence(t *testing.T) {
	c := config(t)
	c.Scoring.Night.ProgressRule = "off" // E3: pins the flat wipe weight
	c.Scoring.Weights.Tank = c.Scoring.Weights.DPS
	c.Scoring.Weights.Tank.Output = 0
	c.Scoring.Weights.Tank.Activity = 0
	c.Scoring.Weights.Tank.Mechanics = 100
	c.Scoring.Weights.Tank.Utility = 0
	c.Scoring.Weights.Tank.Preparation = 0
	kill := fixture("tank")
	a := kill.Players[0]
	kill.ID = "kill"
	wipe := fixture("tank")
	wipe.ID = "wipe"
	wipe.Success = model.Some(0)
	wipe.DurationMs = model.Some(44999)
	ds := []model.Death{mt.DeathOf(a, wipe.ID, wipe.StartMs, model.CauseAvoidable).Owner(model.OwnerPlayer, a.Name).Build()}
	ns := score.Score([]model.Fight{kill, wipe}, ds, nil, c)
	n := ns[0]
	// 100 at weight 1, 60 at weight 0.5*0.5; both have coverage .625
	// (deaths 50 of the 80 that apply to a tank, 1.9.11 C1).
	if n.Tenths != model.Some(920) || n.Coverage != 62 || !slices.Contains(n.Fights[1].Flags, "lowConfidenceFight") {
		t.Fatalf("weighted %+v", n)
	}
	// Local span is 60s in both: the low-confidence flag must use server duration.
	wipe.DurationMs = model.Some(45000)
	n = score.Score([]model.Fight{kill, wipe}, ds, nil, c)[0]
	if n.Tenths != model.Some(867) || slices.Contains(n.Fights[1].Flags, "lowConfidenceFight") {
		t.Fatalf("duration boundary %+v", n)
	}
	trash := fixture("tank")
	trash.ID = "trash"
	trash.Boss = false
	ds = []model.Death{mt.DeathOf(a, trash.ID, trash.StartMs, model.CauseAvoidable).Owner(model.OwnerPlayer, a.Name).Build()}
	n = score.Score([]model.Fight{kill, trash, trash}, ds, nil, c)[0]
	if n.Tenths != model.Some(980) {
		t.Fatalf("trash cap %+v", n)
	}
}
func TestFractionalCoverageThreshold(t *testing.T) {
	c := enchantWeightOnUsed(config(t))
	c.Scoring.MeasureWeights["utility"] = map[string]float64{"future": 100}
	c.Scoring.Weights.Tank.Mechanics = 16.8 // 16.8*.625/70 = .15 (1.9.11 C1, C2)
	c.Scoring.Weights.Tank.Utility = 43.2
	c.Scoring.Confidence.ProvisionalMinCoverage = .151
	n := score.Score([]model.Fight{fixture("tank")}, nil, nil, c)[0]
	if n.Tenths.Present || n.Fights[0].Tenths.Present || n.Coverage != 15 {
		t.Fatal("fight and night thresholds diverged")
	}
}
func TestGatesPurityAndDungeon(t *testing.T) {
	c := config(t)
	f := fixture("dps", "dps", "dps")
	f.InstanceID = 329
	f.GroupSize = 5
	before, _ := json.Marshal(f)
	ns := score.Score([]model.Fight{f}, nil, nil, c)
	after, _ := json.Marshal(f)
	for _, n := range ns {
		if n.Rank.Present || !n.Tenths.Present {
			t.Fatal("dungeon rank or missing score")
		}
	}
	if string(before) != string(after) || !reflect.DeepEqual(ns, score.Score([]model.Fight{f}, nil, nil, c)) {
		t.Fatal("impure/non-deterministic")
	}
	delete(f.Roles, f.Players[0].ID)
	n := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), f.Players[0])
	if n.Tenths.Present || len(n.Fights) != 0 {
		t.Fatal("missing role scored")
	}
	f.Events = nil
	for _, n := range score.Score([]model.Fight{f}, nil, nil, c) {
		if n.Tenths.Present || n.Coverage != 0 || len(n.Fights) != 0 {
			t.Fatal("index scored or emitted an unselected fight")
		}
	}
	f = fixture("dps", "dps")
	f.Partial = true
	for _, n := range score.Score([]model.Fight{f}, nil, nil, c) {
		if n.Tenths.Present || len(n.Fights) != 1 || !slices.Contains(n.Fights[0].Flags, "partialFight") {
			t.Fatal("partial scored or hidden")
		}
	}
	f.Partial = false
	f.InstanceID = 99
	f.GroupSize = 5
	for _, n := range score.Score([]model.Fight{f}, nil, nil, c) {
		if n.Tenths.Present {
			t.Fatal("unknown run scored")
		}
	}
}
