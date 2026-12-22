package main

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// A run label is a summary, not admission evidence for another fight.
func TestRaidMixedRunAdmissionPerFight(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, trashIndex := range []int{0, 1, 2} {
		for _, detail := range []bool{false, true} {
			t.Run(fmt.Sprintf("trash-%d-detail-%v", trashIndex, detail), func(t *testing.T) {
				p := c.Scoring.Fights
				params := fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, ReentryGapMs: p.ReentryGapMs, TankMinMeleeDamageShare: p.TankMinMeleeDamageShare, TankMinUnitHoldSwings: p.TankMinUnitHoldSwings, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, TankCapableClasses: c.TankCapableClasses(), HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind}
				params.BossUnits = func(int64) []fights.CreatureSelector { return []fights.CreatureSelector{{ID: 424242}} }
				if detail {
					params.DetailsFor = func(model.Fight) bool { return true }
				}
				es := []model.Event{{Kind: model.ZoneChange, Zone: &model.Zone{InstanceID: 99}}, {Kind: model.Other, TimeMs: 1000}}
				for i := 0; i < 3; i++ {
					at := int64(100000 + i*200000)
					count := 5
					start, end := modeltest.Encounter(model.Encounter{ID: int64(424242 + i), Name: "Synthetic Construct", InstanceID: model.Some(99), GroupSize: 5, Success: model.Some(1), FightMs: model.Some(60000)}, at, at+60000)
					if i == trashIndex {
						count = 7
					} else {
						es = append(es, start)
					}
					target := model.Actor{ID: "Creature-0-1-99-1-424242-00000001", Name: "Synthetic Construct", Flags: 0xa48}
					for j := 0; j < count; j++ {
						actor := model.Actor{ID: fmt.Sprintf("Player-9999-%08X", j+1), Name: fmt.Sprintf("SyntheticRoster%02d-Example", j+1), Flags: 0x514}
						es = append(es, modeltest.At(at+int64(j+1)*1000).Src(actor).Dst(target).Damage(1000, -1).Landed().Build(), modeltest.At(at+int64(j+1)*1000+1).Src(target).Dst(actor).Damage(100, -1).Landed().Build())
					}
					if i != trashIndex {
						es = append(es, end)
					}
				}
				es = append(es, model.Event{Kind: model.ZoneChange, TimeMs: 800000, Zone: &model.Zone{InstanceID: 0}})
				result, err := fights.Build(es, params)
				if err != nil || len(result.Runs) != 1 {
					t.Fatalf("segmentation: runs=%d err=%v", len(result.Runs), err)
				}
				r := result.Runs[0]
				// Neither boss is admitted: qualifying trash keeps its rows on an
				// Unlisted instance run page, without raid labels or ranks.
				if r.Kind != model.RunUnknown || r.Listed || len(r.Fights) != 3 {
					t.Fatalf("mixed run: kind=%v listed=%v fights=%d", r.Kind, r.Listed, len(r.Fights))
				}
				rows := func(fs []model.Fight) map[string]int {
					out := map[string]int{}
					for _, player := range score.Score(fs, nil, nil, c) {
						for _, s := range player.Fights {
							out[s.FightID]++
						}
					}
					return out
				}
				whole := rows(r.Fights)
				for i, f := range r.Fights {
					kind, _ := c.InstanceKind(f.InstanceID, f.AdmissionGroupSize())
					wantKind, wantSize, wantRows := model.RunUnknown, 5, 0
					if i == trashIndex {
						wantKind, wantSize = model.RunRaid, 7
						if detail {
							wantRows = 7
						}
					}
					if f.Boss == (i == trashIndex) || f.Partial || f.ObservedGroupSize != wantSize || kind != wantKind {
						t.Fatalf("fixture fight=%d boss=%v partial=%v observed=%d kind=%v", i, f.Boss, f.Partial, f.ObservedGroupSize, kind)
					}
					if detail && len(f.Roles) != wantSize {
						t.Fatalf("fixture must infer roles even for unadmitted bosses: fight=%d roles=%d", i, len(f.Roles))
					}
					unknown := r.Details[i].UnscoredReason == "unknownInstance"
					if unknown != (wantKind == model.RunUnknown) {
						t.Errorf("segmentation must gate each fight: fight=%d reason=%q", i, r.Details[i].UnscoredReason)
					}
					if alone := rows([]model.Fight{f})[f.ID]; alone != wantRows || whole[f.ID] != wantRows {
						t.Errorf("per-fight admission: fight=%d boss=%v alone=%d in-raid-run=%d want=%d", i, f.Boss, alone, whole[f.ID], wantRows)
					}
				}
			})
		}
	}
}
