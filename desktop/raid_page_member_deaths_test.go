package main

import (
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// The raid page lists only night members' deaths. The fight projection keeps
// non-members out of f.Players, so this run is handed a trash participant who
// never fought a boss (a caller-supplied run, as the page accepts any run): the
// page-level filter alone must drop that death and keep the member's.
func TestRaidPageDeathsAreNightMembersOnly(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	member, visitor := admissionReviewActor(0), admissionReviewActor(1)
	npc := mt.Creature("Invented Death Construct", 987)
	start, end := mt.Encounter(model.Encounter{ID: 987, Name: npc.Name, GroupSize: 10, InstanceID: model.Some(99), Success: model.Some(1), FightMs: model.Some(60000)}, 100000, 160000)
	events := []model.Event{mt.At(0).Zone(99, "Invented Night", 1).Build(), start, mt.At(101000).Src(member).Dst(npc).Damage(100, -1).Build(), end,
		mt.At(300000).Src(member).Dst(npc).Damage(100, -1).Build(),
		mt.At(300100).Src(npc).Dst(member).Damage(100, -1).Build(),
		mt.At(300200).Dst(member).Died(0).Build(),
		mt.At(340000).Zone(0, "Invented Outside", 0).Build()}
	p := raidFightParams(c)
	p.DetailsFor = func(model.Fight) bool { return true }
	built, err := fights.Build(events, p)
	if err != nil || len(built.Runs) != 1 || len(built.Runs[0].Fights) != 2 {
		t.Fatal("segmentation", err)
	}
	run := built.Runs[0]
	trash := &run.Fights[1]
	if trash.Boss || len(trash.Players) != 1 {
		t.Fatal("fixture lost its member-only trash fight")
	}
	trash.Players = append(trash.Players, visitor)
	trash.Events = append(trash.Events, mt.At(300050).Src(npc).Dst(visitor).Damage(100, -1).Build(), mt.At(300060).Dst(visitor).Died(0).Build())
	sort.SliceStable(trash.Events, func(i, j int) bool { return trash.Events[i].TimeMs < trash.Events[j].TimeMs })
	run.Roster = append(run.Roster, visitor)
	page, err := buildRaidPage(run, logfmt.ParseReport{}, nil, c)
	if err != nil {
		t.Fatal(err)
	}
	if page.Players != 1 || len(page.Deaths) != 1 || page.Deaths[0].Player != member.Name {
		names := []string{}
		for _, d := range page.Deaths {
			names = append(names, d.Player)
		}
		t.Fatalf("page players=%d deaths=%v; only the night member's death belongs on a raid page", page.Players, names)
	}
}
