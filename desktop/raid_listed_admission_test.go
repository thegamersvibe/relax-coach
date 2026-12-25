package main

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestRaidListedRunAdmitsEveryFight(t *testing.T) {
	loaded, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, listedKind := range []string{"raid", "dungeon"} {
		for _, fightInstance := range []int64{0, 8888, 99} {
			for _, detail := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/fight-instance=%d/detail=%v", listedKind, fightInstance, detail), func(t *testing.T) {
					c := loaded.Snapshot()
					c.Instances.Instances = append(c.Instances.Instances, cfg.Instance{ID: 8888, Kind: listedKind, Name: "Synthetic Listed Instance"})
					// A listed raid needs a group above five to read as listed (at
					// five or fewer it reads as unlisted); a listed dungeon is listed
					// at five, where an unlisted fight instance is still unknown.
					group := int64(5)
					if listedKind == "raid" {
						group = 6
					}
					start, end := modeltest.Encounter(model.Encounter{ID: 424242, GroupSize: group, InstanceID: model.Some(8888), Success: model.Some(1), FightMs: model.Some(60000)}, 200000, 260000)
					es := []model.Event{{Kind: model.ZoneChange, Zone: &model.Zone{InstanceID: 8888}}, {Kind: model.Other, TimeMs: 1000}}
					es = append(es, admissionReviewDamage(100000, 1)...)
					es = append(es, start)
					es = append(es, admissionReviewDamage(210000, 5)...)
					es = append(es, end, model.Event{Kind: model.ZoneChange, TimeMs: 400000, Zone: &model.Zone{InstanceID: 0}})
					params := admissionReviewParams(c, detail)
					// A real differing fight ID must not defeat a cfg-listed RAID's run admission.
					// The encounter variant below exercises the actual segmentation finalizer.
					result, err := fights.Build(es, params)
					if err != nil || len(result.Runs) != 1 {
						t.Fatalf("runs=%d err=%v", len(result.Runs), err)
					}
					r := result.Runs[0]
					if !r.Listed || r.Fights[0].Boss || r.Fights[0].ObservedGroupSize != 1 {
						t.Fatal("fixture")
					}
					// Single-fight scoring still carries run context; raw instance remains intact.
					f := r.Fights[0]
					f.InstanceID = fightInstance
					wantRows := 0
					if detail && (listedKind == "raid" || fightInstance != 99) {
						wantRows = 1
					}
					if got := admissionReviewRows([]model.Fight{f}, c)[f.ID]; got != wantRows {
						t.Errorf("one-player trash rows=%d want=%d", got, wantRows)
					}
					// Use a boss marker with a different real instance to exercise segmentation too.
					start.Enc.InstanceID = model.Some(fightInstance)
					es = []model.Event{{Kind: model.ZoneChange, Zone: &model.Zone{InstanceID: 8888}}, start}
					es = append(es, admissionReviewDamage(210000, 1)...)
					es = append(es, end)
					result, err = fights.Build(es, params)
					if err != nil || len(result.Runs) != 1 {
						t.Fatal("segmentation fixture")
					}
					r = result.Runs[0]
					wantUnknown := listedKind != "raid" && fightInstance == 99
					if (r.Details[0].UnscoredReason == "unknownInstance") != wantUnknown {
						t.Errorf("segmentation reason=%q wantUnknown=%v", r.Details[0].UnscoredReason, wantUnknown)
					}
				})
			}
		}
	}
}
