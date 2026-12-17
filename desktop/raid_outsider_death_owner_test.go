package main

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestRaidTrashDeathNeverBlamesOutsiderHealer(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, qualified := range []bool{false, true} {
		member, healer := admissionReviewActor(0), admissionReviewActor(1)
		npc := mt.Creature("Invented Death Construct", 987)
		start, end := mt.Encounter(model.Encounter{ID: 987, Name: npc.Name, InstanceID: model.Some(99), GroupSize: 10, Success: model.Some(1), FightMs: model.Some(60000)}, 1000, 61000)
		events := []model.Event{start, mt.At(2000).Src(member).Dst(npc).Damage(100, -1).Build()}
		if qualified {
			events = append(events, model.Event{TimeMs: 3000, Kind: model.CastSuccess, Src: healer})
		}
		events = append(events, end, mt.At(100000).Src(member).Dst(npc).Damage(100, -1).Build(), mt.At(100001).Src(healer).Dst(member).Heal(100, 0).Build())
		for _, at := range []int64{101000, 103000} {
			e := mt.At(at).Src(npc).Dst(member).Damage(10, -1).Build()
			e.InfoUnit, e.HP, e.HPMax = member.ID, model.Some(30), model.Some(100)
			e.X, e.Y = model.Some(int64(1000)), model.Some(int64(1000))
			events = append(events, e)
		}
		// Scoring 1.10.5 rescue test: the healer's position near the death,
		// 10 yards away (without one the verdict owns nobody, "range unknown").
		near := mt.At(104000).Src(npc).Dst(healer).Damage(1, -1).Build()
		near.InfoUnit, near.HP, near.HPMax, near.X, near.Y = healer.ID, model.Some(99), model.Some(100), model.Some(int64(2000)), model.Some(int64(1000))
		events = append(events, near)
		events = append(events, mt.At(106000).Dst(member).Died(0).Build())
		p := raidFightParams(c)
		p.DetailsFor = func(model.Fight) bool { return true }
		built, err := fights.Build(events, p)
		if err != nil || len(built.Runs) != 1 {
			t.Fatal("segmentation", err)
		}
		run := built.Runs[0]
		b := newRaidPageBuilder(run, func(int) (int8, bool) { return 0, true }, nil, c)
		b.CapturePack()
		defer b.Close()
		for _, f := range run.Fights {
			if err := b.Fight(f, run.EndMs); err != nil {
				t.Fatal(err)
			}
		}
		page, err := b.Page(run, logfmt.ParseReport{}, "")
		if err != nil || page.BrowseError != "" || len(page.BrowsePacks) != 2 || len(b.Deaths()) != 1 || len(page.Deaths) != 1 {
			t.Fatalf("qualified=%v packs=%d deaths=%d browse=%q err=%v", qualified, len(page.BrowsePacks), len(b.Deaths()), page.BrowseError, err)
		}
		d := b.Deaths()[0]
		if qualified {
			if page.Players != 2 || d.Cause != model.CauseUnhealed || d.OwnerKind != model.OwnerHealers || len(d.Owners) != 1 || d.Owners[0] != healer.Name {
				t.Fatalf("qualified healer control lost attribution: players=%d %+v", page.Players, d)
			}
		} else if page.Players != 1 || d.Cause != model.CauseUnresolved || d.OwnerKind != model.OwnerUndecided || len(d.Owners) != 0 {
			t.Fatal("trash-only outsider healer received blame")
		}
	}
}
