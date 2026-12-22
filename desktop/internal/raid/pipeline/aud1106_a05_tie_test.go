package pipeline

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

const a05Unknown = "Kills only (officer rule): 1 boss pull with an unknown outcome was not counted."

func TestA05SplitUnknown(t *testing.T) {
	in := killsOnlyInput(t)
	in.Summary = score.NightSummary{Split: true}
	fs := in.Night.Fights[0]
	fs.FightID = "tie"
	fs.Role = "healer"
	in.Fights["tie"] = explainFight("tie", true)
	in.Night.Fights = append(in.Night.Fights, fs)
	check := func(want ...string) {
		t.Helper()
		why, next := ExplainPlayer(in)
		if !slices.Equal(why, want) || len(next) != 0 {
			t.Errorf("why %q, next %q, want only %q", why, next, want)
		}
	}
	check()
	fs.FightID = "unknown"
	u := explainFight("unknown", true)
	u.Success = model.Opt{}
	in.Fights["unknown"] = u
	in.Night.Fights = append(in.Night.Fights, fs)
	check(a05Unknown)
	in.RunKind = model.RunDungeon
	check()
	in.RunKind = model.RunRaid
	in.Config.Scoring.Night.KillsOnly = false
	check()
}

func a05PageRun(t *testing.T, c cfg.Config) (fights.Run, logfmt.ParseReport) {
	t.Helper()
	params := FightParams(c)
	params.DetailsFor = func(model.Fight) bool { return true }
	var parsed logfmt.ParseReport
	res, err := fights.Read(bytes.NewReader(killsOnlyPagesLog(t)), func(r io.Reader, emit func(model.Event)) error {
		for e := range logfmt.Decode(r, &parsed) {
			emit(e)
		}
		return parsed.ReadError
	}, params)
	if err != nil {
		t.Fatal(err)
	}
	return res.Runs[0], parsed
}

// The page must carry the disclosure even though no night role was elected.
func TestA05SplitPage(t *testing.T) {
	base := testConfig(t)
	c := base.Snapshot()
	c.Scoring.Night = killsOnlyInput(t).Config.Scoring.Night
	run, parsed := a05PageRun(t, c)
	var bosses []int
	for i, f := range run.Fights {
		if f.Boss {
			bosses = append(bosses, i)
		}
	}
	if len(bosses) != 3 {
		t.Fatalf("expected three pulls, got %v", bosses)
	}
	second := &run.Fights[bosses[1]]
	second.Success = model.Some(1)
	second.Roles[hyjalSlash.ID] = "healer"
	for _, unknown := range []bool{true, false} {
		var want []string
		if unknown {
			want = []string{a05Unknown}
		} else {
			run.Fights[bosses[2]].Success = model.Some(0)
		}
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
			found := false
			for _, v := range append(append(slices.Clone(p.Ranked), p.Provisional...), p.Unscored...) {
				if v.Name == hyjalSlash.Name {
					found = true
					if v.Role != "split evenly" || !slices.Equal(v.Why, want) || len(v.Next) != 0 {
						t.Errorf("role %s why %q next %q; want split, %q", v.Role, v.Why, v.Next, want)
					}
				}
			}
			if !found {
				t.Fatal("no split row")
			}
		}
	}
}
