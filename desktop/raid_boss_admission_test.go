package main

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestRaidLabelRequiresAdmittedBoss(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	c = c.Snapshot()
	c.Instances.Instances = append(c.Instances.Instances, cfg.Instance{ID: 8888, Name: "Synthetic Listed Raid", Kind: "raid"})
	for _, tc := range []struct {
		instance int64
		count    int
	}{{529, 10}, {0, 7}, {329, 10}, {8888, 10}} {
		for _, boss := range []string{"none", "unadmitted", "start-end", "end-only"} {
			for _, detail := range []bool{false, true} {
				t.Run(fmt.Sprintf("instance=%d/boss=%s/detail=%v", tc.instance, boss, detail), func(t *testing.T) {
					es := []model.Event{{Kind: model.Other, TimeMs: 1000}}
					if tc.instance != 0 {
						es = append(es, model.Event{Kind: model.ZoneChange, TimeMs: 2000, Zone: &model.Zone{InstanceID: tc.instance}})
					}
					es = append(es, admissionReviewDamage(100000, tc.count)...)
					trashEvents := append([]model.Event(nil), es...)
					if boss != "none" {
						count := tc.count
						if boss == "unadmitted" {
							count = 5
						}
						start, end := modeltest.Encounter(model.Encounter{ID: 424242, GroupSize: 5, InstanceID: model.Some(tc.instance), Success: model.Some(1), FightMs: model.Some(60000)}, 200000, 260000)
						if boss == "end-only" {
							es = append(es, end)
							es = append(es, admissionReviewDamage(260001, count)...)
						} else {
							es = append(es, start)
							es = append(es, admissionReviewDamage(210000, count)...)
							es = append(es, end)
						}
					}
					es = append(es, model.Event{Kind: model.ZoneChange, TimeMs: 400000, Zone: &model.Zone{InstanceID: 0}})
					result, err := fights.Build(es, admissionReviewParams(c, detail))
					if err != nil || len(result.Runs) != 1 {
						t.Fatalf("runs=%d err=%v", len(result.Runs), err)
					}
					r := result.Runs[0]
					want := model.RunUnknown
					if boss == "start-end" || boss == "end-only" {
						want = model.RunRaid
					}
					if tc.instance == 329 {
						want = model.RunDungeon
					}
					if tc.instance == 8888 && boss != "none" {
						want = model.RunRaid
					}
					if r.Kind != want {
						t.Errorf("run kind=%v want=%v", r.Kind, want)
					}
					if r.Listed != (tc.instance == 329 || tc.instance == 8888) {
						t.Errorf("listed=%v", r.Listed)
					}
					if detail {
						// Build actual standalone trash: slicing an already projected
						// raid night cannot restore its correctly excluded outsiders.
						trashEvents = append(trashEvents, es[len(es)-1])
						trashRun, err := fights.Build(trashEvents, admissionReviewParams(c, true))
						if err != nil || len(trashRun.Runs) != 1 || len(trashRun.Runs[0].Fights) != 1 {
							t.Fatal("standalone trash segmentation", err)
						}
						standalone := admissionReviewRows(trashRun.Runs[0].Fights, c)
						if standalone[trashRun.Runs[0].Fights[0].ID] != tc.count {
							t.Fatal("standalone trash lost admitted members")
						}
						// A raid night publishes only its boss participants; non-raids
						// still retain every eligible trash participant.
						wantTrash := tc.count
						if want == model.RunRaid && boss == "unadmitted" {
							wantTrash = 5
						}
						rows := admissionReviewRows(r.Fights, c)
						if rows[r.Fights[0].ID] != wantTrash {
							t.Errorf("trash rows=%d want=%d", rows[r.Fights[0].ID], wantTrash)
						}
						for _, p := range score.Score(r.Fights, nil, nil, c) {
							if want != model.RunRaid && p.Rank.Present {
								t.Error("non-raid run ranked")
							}
						}
						page, err := buildRaidPage(r, logfmt.ParseReport{}, nil, c)
						if err != nil {
							t.Fatal(err)
						}
						pageRows, wantRows := 0, 0
						for _, n := range rows {
							wantRows += n
						}
						for _, group := range [][]raidPlayerView{page.Ranked, page.Provisional, page.Unscored} {
							for _, p := range group {
								pageRows += len(p.Fights)
							}
						}
						if pageRows != wantRows {
							t.Errorf("page rows=%d want admitted rows=%d", pageRows, wantRows)
						}
						if page.Dungeon != (want == model.RunDungeon) {
							t.Errorf("page dungeon=%v", page.Dungeon)
						}
					}
				})
			}
		}
	}
}
