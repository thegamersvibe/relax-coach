package main

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// #186: the page passes the run's kind to EXPLAIN, so a raid night's wipes
// line shows the progress weight its score used. A dungeon page has no
// EXPLAIN (page.go: only a raid explains); its score keeps the flat wipe
// weight (score.TestE3DungeonProgressWipeKeepsTheFlatWeight) and EXPLAIN for
// a dungeon run says so (pipeline.TestExplainWipesLineIsFlatInADungeon).
func TestRaidPageWipesLineFollowsTheRunKind(t *testing.T) {
	for _, tc := range []struct {
		name      string
		kind      model.RunKind
		instance  int64
		size      int
		killsOnly bool
		want      string
	}{
		{"dungeon", model.RunDungeon, 329, 5, false, ""},
		// The night card cuts the Wipes line at " (" (COMPILED D22). The progress
		// and farm weights stay pinned on ExplainPlayer's line in the pipeline
		// tests (explain_test.go, explain_facts_test.go).
		{"raid", model.RunRaid, 99, 10, false, "Wipes: 1 of 2 counted boss fights were wipes"},
		// The officers' Kills only rule is a raid's: without the run kind the
		// card would score kills only and not say so.
		{"raid, kills only", model.RunRaid, 99, 10, true, "Kills only (officer rule): 1 boss kill counted; wipes and trash are not in this score."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := raidPrepConfig(t)
			if tc.killsOnly {
				n := &c.Scoring.Night // what the hosted rule sets (cfg/hosted_night.go)
				n.KillsOnly, n.TrashShare, n.WipeWeight, n.FarmWipeWeight, n.ProgressRule = true, 0, 0, 0, "off"
			}
			r := raidPageFixture()
			kill := r.Fights[0]
			wipe := kill
			wipe.ID = "wipe-" + kill.ID
			wipe.Success = model.Some(0)
			shift := kill.EndMs - kill.StartMs + 60000
			wipe.StartMs, wipe.EndMs = kill.StartMs-shift, kill.EndMs-shift
			wipe.Events = append([]model.Event(nil), kill.Events...)
			for i := range wipe.Events {
				wipe.Events[i].TimeMs -= shift
			}
			run := fights.Run{Kind: tc.kind, InstanceID: tc.instance, StartMs: wipe.StartMs, EndMs: kill.EndMs, Logger: r.Logger, Roster: r.Roster}
			for _, f := range []model.Fight{wipe, kill} {
				f.InstanceID, f.RunInstanceID, f.GroupSize = tc.instance, tc.instance, tc.size
				run.Fights = append(run.Fights, f)
			}
			p, err := buildRaidPage(run, logfmt.ParseReport{}, nil, c)
			if err != nil {
				t.Fatal(err)
			}
			lines := 0
			for _, v := range append(append(append([]pipeline.PlayerView{}, p.Ranked...), p.Provisional...), p.Unscored...) {
				for _, l := range v.Why {
					if strings.HasPrefix(l, "Wipes: ") || strings.HasPrefix(l, "Kills only") {
						lines++
						if l != tc.want {
							t.Fatalf("wipes line:\n%s\nwant:\n%s", l, tc.want)
						}
					}
				}
			}
			if lines == 0 && tc.want != "" {
				t.Fatal("no wipes or kills-only line on the page")
			}
		})
	}
}
