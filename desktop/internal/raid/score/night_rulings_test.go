package score_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Follow-up ruling (a): when EVERY fight of the elected role lacks the core
// part, the night keeps the score of its measured parts (as before the
// per-fight core rule) and is shown unranked with the core reason.
func TestCorelessNightKeepsMeasuredScore(t *testing.T) {
	c := config(t)
	c.Scoring.Weights.DPS = cfg.PartWeights{Output: 50, Activity: 50}
	// Oracle: the same night with no DPS core list, where every fight counts.
	free := config(t)
	free.Scoring.Weights.DPS = c.Scoring.Weights.DPS
	free.Scoring.CoreParts["dps"] = nil
	// 50% coverage ranks, so only the core guard can unrank the night.
	c.Scoring.Confidence.MinCoverage, free.Scoring.Confidence.MinCoverage = .4, .4
	var fights []model.Fight
	for i := 0; i < 3; i++ {
		f := coreless(fixture("dps", "dps"), fmt.Sprintf("coreless-%d", i))
		f.Boss = i < 2
		if i == 1 {
			f.Success = model.Some(0) // a wipe weighs differently from a kill
		}
		fights = append(fights, f)
	}
	for _, order := range [][]model.Fight{fights, {fights[2], fights[1], fights[0]}} {
		got := score.Score(order, nil, nil, c)
		want := score.Score(order, nil, nil, free)
		for i := range got {
			n, w := got[i], want[i]
			if !n.Tenths.Present || n.Tenths != w.Tenths || n.Coverage != w.Coverage || n.Coverage != 50 {
				t.Fatalf("coreless night: score=%v/%v coverage=%d/%d", n.Tenths, w.Tenths, n.Coverage, w.Coverage)
			}
			if n.Rank.Present || n.UnrankedReason != "core part not measured: output" {
				t.Fatalf("coreless night: rank=%v reason=%q", n.Rank, n.UnrankedReason)
			}
			if !w.Rank.Present {
				t.Fatal("oracle control: the same night ranks without a core list")
			}
		}
		checkStream(t, model.RunRaid, order, c)
	}
	// Mixed control: other fights measure the core, so the coreless fight adds
	// nothing (no weight either) and the night is the measured fights' night.
	mixed := []model.Fight{fights[0]}
	for i := 0; i < 3; i++ {
		f := fixture("dps", "dps")
		f.ID = fmt.Sprintf("measured-%d", i)
		mixed = append(mixed, f)
	}
	n := score.Score(mixed, nil, nil, c)[0]
	alone := score.Score(mixed[1:], nil, nil, c)[0]
	if !n.Rank.Present || n.UnrankedReason != "" || n.Tenths != alone.Tenths || n.Coverage != alone.Coverage || n.Coverage != 100 {
		t.Fatalf("mixed night: score=%v/%v coverage=%d rank=%v reason=%q", n.Tenths, alone.Tenths, n.Coverage, n.Rank, n.UnrankedReason)
	}
	checkStream(t, model.RunRaid, mixed, c)
}

// Follow-up ruling (b): non-raid runs never get the lone-tank reason (one tank
// per dungeon by design); a raid lone-tank night still does. The run label is
// segmentation's (NewNight's runKind), not the fights' admission.
func TestLoneTankReasonOnlyInRaids(t *testing.T) {
	c := tankMechanicsConfig(t)
	lone := "no second tank to compare with"
	for _, tc := range []struct {
		name   string
		edit   func(f *model.Fight)
		kind   model.RunKind // the label segmentation gives this run
		want   string
		scored bool
	}{
		{name: "raid", kind: model.RunRaid, want: lone, scored: true},
		{name: "dungeon", edit: func(f *model.Fight) { f.InstanceID, f.GroupSize = 329, 5 }, kind: model.RunDungeon, scored: true},
		// A listed dungeon zone whose boss reports an unlisted raid-size
		// instance: every fight is admitted as a raid, the run is a dungeon.
		{name: "dungeon-zone-unlisted-boss-instance", kind: model.RunDungeon, scored: true},
		{name: "raid-trash-only", edit: func(f *model.Fight) { f.Boss = false }, kind: model.RunUnknown, scored: false},
		// Admitted, scored boss fights in a run segmentation left unlabelled.
		{name: "unknown-run-kind-scored", kind: model.RunUnknown, scored: true},
		{name: "unknown-instance", edit: func(f *model.Fight) { f.InstanceID, f.GroupSize = 424242, 5 }, kind: model.RunUnknown, scored: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var fights []model.Fight
			for i := 0; i < 2; i++ {
				f := fixture("tank", "dps", "dps")
				f.ID = fmt.Sprintf("%s-%d", tc.name, i)
				if tc.edit != nil {
					tc.edit(&f)
				}
				fights = append(fights, f)
			}
			night := score.NewNight(tc.kind, fights, nil, c)
			for _, f := range fights {
				night.Fight(f, nil)
			}
			n := playerScore(t, night.Result(), fights[0].Players[0])
			if n.UnrankedReason != tc.want || (tc.want != "" && n.Rank.Present) {
				t.Fatalf("tank: rank=%v reason=%q", n.Rank, n.UnrankedReason)
			}
			// A run whose fights are admitted as non-raid has no ranks at all.
			if tc.name == "dungeon" && n.Rank.Present {
				t.Fatal("dungeon tank ranked")
			}
			if tc.scored && (!n.Tenths.Present || len(n.Fights) != 2) {
				t.Fatalf("tank: score=%v fights=%d", n.Tenths, len(n.Fights))
			}
			// Judged runs keep the tank rows, so the reason (not the role) is tested.
			if judged := tc.name != "unknown-instance"; judged && (len(n.Fights) != 2 || n.Fights[0].Role != "tank") {
				t.Fatalf("tank rows: %d", len(n.Fights))
			}
			if tc.name == "dungeon-zone-unlisted-boss-instance" || tc.name == "unknown-run-kind-scored" {
				// Control: the fights' own admission would have called it a raid.
				if k, _ := fights[0].AdmissionKind(c.InstanceKind); k != model.RunRaid {
					t.Fatalf("fixture admission kind %d", k)
				}
				if batch := playerScore(t, score.Score(fights, nil, nil, c), fights[0].Players[0]); batch.UnrankedReason != lone {
					t.Fatalf("admission-labelled control: reason=%q", batch.UnrankedReason)
				}
				return
			}
			if tc.name != "dungeon" && tc.name != "raid" {
				return
			}
			if !reflect.DeepEqual(night.Result(), score.Score(fights, nil, nil, c)) {
				t.Fatal("NewNight with the matching label diverged from Score")
			}
		})
	}
}

// Finding N1: unranked-reason precedence on a raid lone-tank night is
// "not enough measured data" > core part missing all night > lone tank.
func TestUnrankedReasonPrecedenceLoneTank(t *testing.T) {
	for _, tc := range []struct {
		name   string
		edit   func(c *cfg.Config, fights []model.Fight)
		prep   bool
		want   string
		scored bool
	}{
		{
			// Partial fights are not scored, so the night has no score.
			name: "no-scored-fights", want: "not enough measured data",
			edit: func(c *cfg.Config, fights []model.Fight) {
				for i := range fights {
					fights[i].Partial = true
				}
			},
		},
		{
			// Mechanics (the tank core) unmeasured all night; preparation
			// alone scores the fights, so the night keeps a score (ruling a).
			name: "core-missing-all-night", want: "core part not measured: mechanics", prep: true, scored: true,
			edit: func(c *cfg.Config, _ []model.Fight) {
				c.Scoring.Weights.Tank = cfg.PartWeights{Preparation: 100}
				delete(c.Scoring.MeasureWeights, "mechanics")
			},
		},
		{name: "core-measured", want: "no second tank to compare with", scored: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := tankMechanicsConfig(t)
			var fights []model.Fight
			for i := 0; i < 2; i++ {
				f := fixture("tank", "dps", "dps")
				f.ID = fmt.Sprintf("%s-%d", tc.name, i)
				fights = append(fights, f)
			}
			if tc.edit != nil {
				tc.edit(&c, fights)
			}
			var reports []model.PrepReport
			if tc.prep {
				reports = []model.PrepReport{stock(fights[0].Players[0])}
			}
			night := score.NewNight(model.RunRaid, fights, reports, c)
			for _, f := range fights {
				night.Fight(f, nil)
			}
			n := playerScore(t, night.Result(), fights[0].Players[0])
			if n.UnrankedReason != tc.want || n.Rank.Present || n.Tenths.Present != tc.scored || len(n.Fights) != 2 || n.Fights[0].Role != "tank" {
				t.Fatalf("score=%v rank=%v reason=%q fights=%d", n.Tenths, n.Rank, n.UnrankedReason, len(n.Fights))
			}
		})
	}
}

// Finding N5: the page's night-by-part table reads the same fights as the
// score. A fight lacking the core part is left out when another fight
// measured it, and kept when no fight did (ruling a).
func TestNightTableUsesScoredFights(t *testing.T) {
	c := config(t)
	c.Scoring.Weights.DPS = cfg.PartWeights{Output: 50, Activity: 50}
	var measured []model.Fight
	for i := 0; i < 3; i++ {
		f := fixture("dps", "dps")
		f.ID = fmt.Sprintf("measured-%d", i)
		measured = append(measured, f)
	}
	missing := coreless(measured[0], "coreless")
	// Extra casts for player 0 only give him a different (peer-relative)
	// activity part in the core-less fight.
	for k := 1; k <= 20; k++ {
		missing.Events = append(missing.Events, model.Event{TimeMs: 110000 + int64(k)*1500, Kind: model.CastSuccess, Src: missing.Players[0]})
	}
	summary := func(fights []model.Fight) score.NightSummary {
		t.Helper()
		n := score.Score(fights, nil, nil, c)[0]
		s, err := score.NightRoleParts(fights, n, c)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	// The core-less fight's activity differs, so including it would move the mean.
	alone := summary([]model.Fight{missing})
	want := summary(measured)
	if alone.Parts["activity"] == nil || want.Parts["activity"] == nil || alone.Parts["activity"].Cmp(want.Parts["activity"]) == 0 {
		t.Fatal("fixture: the core-less fight needs a different activity part")
	}
	got := summary(append(append([]model.Fight{}, measured...), missing))
	if len(got.Parts) != len(want.Parts) {
		t.Fatalf("parts=%d want %d", len(got.Parts), len(want.Parts))
	}
	for name, v := range want.Parts {
		if got.Parts[name] == nil || got.Parts[name].Cmp(v) != 0 {
			t.Fatalf("%s: table=%v, score inputs=%v", name, got.Parts[name], v)
		}
	}
	// Core never measured: the table keeps those fights, as the score does.
	if alone.Parts["output"] != nil || alone.Parts["activity"] == nil {
		t.Fatal("core-less night table dropped its measured parts")
	}
}
