package pipeline

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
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

// Score a single pull through the page builder. Give weight only to Output
// and add-only Utility: Output must own the entire remaining gap.
func TestA05LossPage(t *testing.T) {
	base := testConfig(t)
	c := base.Snapshot()
	w := &c.Scoring.Weights.Healer
	w.Output, w.Activity, w.Mechanics, w.Preparation, w.Mana = 82, 0, 0, 0, 0
	run, parsed := a05PageRun(t, c)
	f := run.Fights[slices.IndexFunc(run.Fights, func(f model.Fight) bool { return f.Boss })]
	a, b, d := hyjalWater, hyjalDps, hyjalTank
	f.Roles[a.ID], f.Roles[b.ID] = "healer", "healer"
	run.ClassCasts = map[string][]string{a.ID: {"PRIEST"}, b.ID: {"PRIEST"}}
	boss := model.Actor{ID: f.BossUnits[0]}
	for i := int64(0); i < 6; i++ {
		at := f.StartMs + 1000 + i*2000
		cure := mt.At(at+500).Src(a).Dst(d).Spell(528, "Cure").Build()
		cure.Kind, cure.ExtraSpellID, cure.AuraType = model.Dispel, model.Some(900001), "DEBUFF"
		f.Events = append(f.Events,
			mt.At(at).Src(boss).Dst(d).Damage(1000, -1).Build(),
			mt.At(at+50).Src(a).Dst(d).Heal(100, 0).Build(),
			mt.At(at+100).Src(b).Dst(d).Heal(900, 0).Build(),
			mt.At(at+200).Src(boss).Dst(d).Spell(900001, "Rot").Aura(model.AuraApplied, "DEBUFF").Build(), cure)
	}
	slices.SortStableFunc(f.Events, func(a, b model.Event) int { return int(a.TimeMs - b.TimeMs) })
	run.Fights = []model.Fight{f}
	page, err := BuildPage(run, parsed, nil, c, Options{Engine: "test", PackFormats: []int{}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	var saved Page
	if err = json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Page{page, saved} {
		rows := append(slices.Clone(p.Ranked), p.Provisional...)
		i := slices.IndexFunc(rows, func(v PlayerView) bool { return v.Name == a.Name })
		if i < 0 {
			t.Fatal("missing healer")
		}
		v := rows[i]
		var whole, tenth int64
		if _, err = fmt.Sscanf(v.Score, "%d.%d", &whole, &tenth); err != nil {
			t.Fatal(err)
		}
		gap := fullTenths - whole*tenthsPerPoint - tenth
		u := v.Fights[0].Parts[3]
		if u.Name != "utility" || u.Score != "100.0" || u.Coverage != 50 || gap <= 0 || !strings.Contains(a05PartLine(v.Why, "Output"), fmt.Sprintf("(−%d.%d):", gap/10, gap%10)) {
			t.Fatalf("score %s, utility %s/%s/%d, Why %v", v.Score, u.Name, u.Score, u.Coverage, v.Why)
		}
	}
}

// a05PartLine finds a part's Why line by its name, after an optional
// "Pull N: " prefix (1.10.6 A10 names the pull when the night has one).
func a05PartLine(why []string, part string) string {
	for _, l := range why {
		if rest, ok := strings.CutPrefix(l, "Pull "); ok {
			if n, after, found := strings.Cut(rest, ": "); found && n != "" && strings.Trim(n, "0123456789") == "" {
				l = after
			}
		}
		if strings.HasPrefix(l, part+" ") {
			return l
		}
	}
	return ""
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
	t.Run("team measure alone", func(t *testing.T) {
		in := a05LossInput(t, false)
		f := &in.Night.Fights[0]
		// Team-only Output has full displayed coverage with no peer,
		// but carries only the team's half of the weight.
		f.Parts[0].Evidence.Counts["measured.healer_team"] = 1
		f.Tenths = model.Some(733)
		in.Night.Tenths = f.Tenths
		checkA05Loss(t, in, "13.4", "13.3")
	})
	t.Run("trash share", func(t *testing.T) {
		in := a05LossInput(t, true)
		other := a05LossInput(t, false).Night.Fights[0]
		other.FightID = "trash"
		other.Parts[0].Tenths = model.Some(800)
		other.Parts[1].Tenths = model.Some(600)
		in.Fights["trash"] = model.Fight{ID: "trash", DurationMs: model.Some(60000)}
		in.Night.Fights = append(in.Night.Fights, other)
		in.Night.Tenths = model.Some(748)
		checkA05Loss(t, in, "16.3", "8.9")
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
