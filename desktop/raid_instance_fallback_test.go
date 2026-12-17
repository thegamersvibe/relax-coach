package main

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func admissionReviewParams(c cfg.Config, detail bool) fights.Params {
	p := c.Scoring.Fights
	out := fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, ReentryGapMs: p.ReentryGapMs, TankMinMeleeDamageShare: p.TankMinMeleeDamageShare, TankMinUnitHoldSwings: p.TankMinUnitHoldSwings, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, TankCapableClasses: c.TankCapableClasses(), HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind, ClassSpell: c.ClassSpellLookup()}
	out.BossUnits = func(int64) []fights.CreatureSelector { return []fights.CreatureSelector{{ID: 424242}} }
	if detail {
		out.DetailsFor = func(model.Fight) bool { return true }
	}
	return out
}
func admissionReviewActor(i int) model.Actor {
	return model.Actor{ID: fmt.Sprintf("Player-9999-%08X", i+1), Name: fmt.Sprintf("SyntheticReview%02d-Example", i+1), Flags: 0x514}
}
func admissionReviewDamage(at int64, count int) []model.Event {
	npc := model.Actor{ID: "Creature-0-1-99-1-424242-00000001", Name: "Synthetic Construct", Flags: 0xa48}
	var es []model.Event
	for i := 0; i < count; i++ {
		a := admissionReviewActor(i)
		es = append(es, modeltest.At(at+int64(i)*2).Src(a).Dst(npc).Damage(1000, -1).Landed().Build(), modeltest.At(at+int64(i)*2+1).Src(npc).Dst(a).Damage(100, -1).Landed().Build())
	}
	return es
}
func admissionReviewRows(fs []model.Fight, c cfg.Config) map[string]int {
	out := map[string]int{}
	for _, p := range score.Score(fs, nil, nil, c) {
		for _, f := range p.Fights {
			out[f.FightID]++
		}
	}
	return out
}

func TestRaidListedInstanceFallback(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"pre-start-trash", "missing-start-instance", "end-only", "different-instance"} {
		for _, detail := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/detail=%v", mode, detail), func(t *testing.T) {
				es := []model.Event{{Kind: model.Other, TimeMs: 1000}}
				if mode != "pre-start-trash" {
					es = append(es, model.Event{Kind: model.ZoneChange, TimeMs: 2000, Zone: &model.Zone{InstanceID: 329}})
				}
				start, end := modeltest.Encounter(model.Encounter{ID: 424242, Name: "Synthetic Construct", GroupSize: 5, Success: model.Some(1), FightMs: model.Some(60000)}, 100000, 160000)
				target := 0
				switch mode {
				case "pre-start-trash":
					es = append(es, admissionReviewDamage(100000, 5)...)
					start.TimeMs, end.TimeMs = 200000, 260000
					start.Enc.InstanceID = model.Some(329)
					es = append(es, start)
					es = append(es, admissionReviewDamage(210000, 5)...)
					es = append(es, end)
				case "end-only":
					es = append(es, end)
					es = append(es, admissionReviewDamage(160001, 5)...)
				default:
					if mode == "different-instance" {
						start.Enc.InstanceID = model.Some(99)
					}
					es = append(es, start)
					es = append(es, admissionReviewDamage(110000, 5)...)
					es = append(es, end)
				}
				if mode == "missing-start-instance" || mode == "end-only" {
					// A later encounter supplies the run's known instance, as on the
					// pre-regression scorer; the earlier fight keeps its raw zero ID.
					knownStart, knownEnd := modeltest.Encounter(model.Encounter{ID: 424243, GroupSize: 5, InstanceID: model.Some(329), Success: model.Some(1), FightMs: model.Some(60000)}, 200000, 260000)
					es = append(es, knownStart)
					es = append(es, admissionReviewDamage(210000, 5)...)
					es = append(es, knownEnd)
				}
				es = append(es, model.Event{Kind: model.ZoneChange, TimeMs: 400000, Zone: &model.Zone{InstanceID: 0}})
				result, err := fights.Build(es, admissionReviewParams(c, detail))
				if err != nil || len(result.Runs) != 1 {
					t.Fatalf("runs=%d err=%v", len(result.Runs), err)
				}
				r := result.Runs[0]
				f := r.Fights[target]
				wantID := int64(0)
				if mode == "different-instance" {
					wantID = 99
				}
				if r.InstanceID != 329 || f.InstanceID != wantID || f.ObservedGroupSize != 5 {
					t.Fatalf("fixture: run=%d fight=%d observed=%d", r.InstanceID, f.InstanceID, f.ObservedGroupSize)
				}
				unknown := mode == "different-instance"
				if (r.Details[target].UnscoredReason == "unknownInstance") != unknown {
					t.Errorf("reason=%q wantUnknown=%v", r.Details[target].UnscoredReason, unknown)
				}
				wantRows := 0
				if detail && !unknown {
					wantRows = 5
				}
				whole, alone := admissionReviewRows(r.Fights, c)[f.ID], admissionReviewRows([]model.Fight{f}, c)[f.ID]
				if whole != wantRows || alone != wantRows {
					t.Errorf("score rows: whole=%d alone=%d want=%d", whole, alone, wantRows)
				}
			})
		}
	}
}
