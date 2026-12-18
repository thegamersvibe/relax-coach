package pipeline

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Only Output, Activity and possibly Utility are measured. The first two
// have equal weight; the third measures only the dispels half (9, not 18).
func a05LossInput(t *testing.T, utility bool) ExplainInput {
	t.Helper()
	in := healerExplainInput(t)
	f := &in.Night.Fights[0]
	f.Parts = []model.Part{
		part("output", 600, counts("answered_effective", 1000, "team_answered", 4000, "baseline_players", 2)),
		part("activity", 800, counts("need_ms", 50000, "need_active_ms", 40000)),
		{Name: "utility", NotBuilt: true},
	}
	f.Tenths = model.Some(700)
	if utility {
		u := part("utility", 1000, counts("measured.dispels", 1, "points_tenths.dispels", 1000))
		u.Coverage = 50
		f.Parts[2] = u
		f.Tenths = model.Some(750)
	}
	in.Night.Tenths = f.Tenths
	return in
}

func checkA05Loss(t *testing.T, in ExplainInput, out, activity string) {
	t.Helper()
	var err error
	in.Summary, err = score.NightRoleParts(in.RunKind, slices.Collect(maps.Values(in.Fights)), in.Night, in.Config)
	if err != nil {
		t.Fatal(err)
	}
	why, next, diag := explainPlayer(in)
	appWhy, appNext := ExplainPlayer(in)
	if !slices.Equal(why, appWhy) || !slices.Equal(next, appNext) {
		t.Fatal("page and diagnostics disagree")
	}
	raw, err := json.Marshal(PlayerView{Why: appWhy, Next: appNext})
	if err != nil {
		t.Fatal(err)
	}
	var stored PlayerView
	if err = json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	for _, lines := range [][]string{diag, appWhy, stored.Why} {
		var lost int64
		for i, name := range []string{"Output", "Activity"} {
			l := lineOf(lines, name)
			want := []string{out, activity}[i]
			if !strings.Contains(l, "(−"+want+"):") {
				t.Fatalf("want %s −%s, got %q", name, want, l)
			}
			var whole, tenth int64
			if _, err := fmt.Sscanf(strings.SplitN(l, "(−", 2)[1], "%d.%d", &whole, &tenth); err != nil {
				t.Fatal(err)
			}
			lost += whole*10 + tenth
		}
		if lost+in.Night.Tenths.V != 1000 {
			t.Errorf("loss %d + score %d does not total 1000", lost, in.Night.Tenths.V)
		}
	}
}

func TestA05AppliedLoss(t *testing.T) {
	t.Run("not counted", func(t *testing.T) { checkA05Loss(t, a05LossInput(t, false), "20.0", "10.0") })
	t.Run("counted", func(t *testing.T) { checkA05Loss(t, a05LossInput(t, true), "16.7", "8.3") })
	t.Run("one of two", func(t *testing.T) {
		in := a05LossInput(t, true)
		other := a05LossInput(t, false).Night.Fights[0]
		other.FightID = "second"
		in.Fights["second"] = explainFight("second", true)
		in.Night.Fights = append(in.Night.Fights, other)
		in.Night.Tenths = model.Some(725)
		checkA05Loss(t, in, "18.3", "9.2")
	})
	t.Run("equal Utility adds no loss", func(t *testing.T) {
		in := a05LossInput(t, true)
		f := &in.Night.Fights[0]
		f.Parts[2].Tenths = model.Some(700)
		f.Parts[2].Evidence.Counts["points_tenths.dispels"] = 700
		f.Tenths = model.Some(700)
		in.Night.Tenths = f.Tenths
		checkA05Loss(t, in, "20.0", "10.0")
	})
	t.Run("unequal coverage", func(t *testing.T) {
		in := a05LossInput(t, true)
		other := a05LossInput(t, false).Night.Fights[0]
		other.FightID = "second"
		other.Coverage = 45
		other.Parts[0].Tenths = model.Some(800)
		other.Parts[1].Tenths = model.Some(600)
		in.Fights["second"] = explainFight("second", true)
		in.Night.Fights = append(in.Night.Fights, other)
		in.Night.Tenths = model.Some(733)
		checkA05Loss(t, in, "14.5", "12.2")
	})
	t.Run("rounding", func(t *testing.T) {
		in := a05LossInput(t, true)
		f := &in.Night.Fights[0]
		f.Parts[0].Tenths = model.Some(500)
		f.Parts[1].Tenths = model.Some(500)
		f.Tenths = model.Some(583)
		in.Night.Tenths = f.Tenths
		checkA05Loss(t, in, "20.9", "20.8")
	})
}
