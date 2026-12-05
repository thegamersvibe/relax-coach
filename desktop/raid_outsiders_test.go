package main

import (
	"encoding/json"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestRaidNightMemberTrashDeathRegardlessOfAffiliation(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, bossFirst := range []bool{false, true} {
		for _, flags := range []uint32{0x518, 0x528, 0} {
			member := admissionReviewActor(0)
			npc := mt.Creature("Invented Night Construct", 987)
			bossAt, trashAt := int64(100000), int64(200000)
			if !bossFirst {
				bossAt, trashAt = trashAt, bossAt
			}
			start, end := mt.Encounter(model.Encounter{ID: 987, Name: npc.Name, GroupSize: 10, InstanceID: model.Some(99), Success: model.Some(1), FightMs: model.Some(60000)}, bossAt, bossAt+60000)
			boss := []model.Event{start, mt.At(bossAt+1000).Src(member).Dst(npc).Damage(100, -1).Build(), end}
			member.Flags = flags
			// The proved member is only a target, never a damage/healing source.
			// Even explicit outsider affiliation on the death cannot revoke proof.
			trash := []model.Event{mt.At(trashAt).Src(npc).Dst(member).Damage(100, -1).Build(), mt.At(trashAt + 1000).Dst(member).Died(0).Build()}
			events := []model.Event{mt.At(0).Zone(99, "Invented Night", 1).Build()}
			if bossFirst {
				events = append(events, boss...)
				events = append(events, trash...)
			} else {
				events = append(events, trash...)
				events = append(events, boss...)
			}
			p := raidFightParams(c)
			p.DetailsFor = func(model.Fight) bool { return true }
			built, err := fights.Build(events, p)
			if err != nil || len(built.Runs) != 1 {
				t.Fatal("segmentation", err)
			}
			page, err := buildRaidPage(built.Runs[0], logfmt.ParseReport{}, nil, c)
			if err != nil {
				t.Fatal(err)
			}
			if page.Players != 1 || page.Trash != 1 || len(page.Deaths) != 1 {
				t.Fatalf("bossFirst=%v flags=%x players=%d trash=%d deaths=%d", bossFirst, flags, page.Players, page.Trash, len(page.Deaths))
			}
			var doc struct {
				Players map[string]struct {
					Fights map[string]json.RawMessage
					Deaths []json.RawMessage
				}
				Fights []json.RawMessage
			}
			if err := json.Unmarshal(page.NightFile.Bytes, &doc); err != nil {
				t.Fatal(err)
			}
			row := doc.Players[member.Name]
			if len(doc.Players) != 1 || len(doc.Fights) != 2 || len(row.Fights) != 2 || len(row.Deaths) != 1 {
				t.Fatal("target-only trash participation or death missing from published night")
			}
		}
	}
}

func TestRaidPageListsOnlyBossParticipants(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	member, replacement, trashOnly := admissionReviewActor(0), admissionReviewActor(1), admissionReviewActor(2)
	visitor := admissionReviewActor(3)
	visitor.Flags = 0
	npc := mt.Creature("Invented Page Construct", 987)
	var events []model.Event
	for i, p := range []model.Actor{member, replacement} {
		at := int64(100000 + i*100000)
		start, end := mt.Encounter(model.Encounter{ID: int64(987 + i), Name: npc.Name, GroupSize: 10, InstanceID: model.Some(99), Success: model.Some(1), FightMs: model.Some(60000)}, at, at+60000)
		events = append(events, start, mt.At(at+1000).Src(p).Dst(npc).Damage(100, -1).Build(), end)
	}
	// Keep a real night member in this populated trash fight. Trash-only
	// evidence no longer makes a fight publishable under the per-night rule.
	unflagged := member
	unflagged.Flags = 0
	events = append(events,
		mt.At(300000).Src(unflagged).Dst(npc).Damage(100, -1).Build(),
		mt.At(300000).Src(trashOnly).Dst(npc).Damage(100, -1).Build(),
		mt.At(300001).Dst(trashOnly).Died(0).Build(),
		mt.At(320000).Src(visitor).Dst(npc).Damage(100, -1).Build(),
		mt.At(340000).Zone(0, "Invented Outside", 0).Build())
	p := raidFightParams(c)
	p.DetailsFor = func(model.Fight) bool { return true }
	built, err := fights.Build(events, p)
	if err != nil || len(built.Runs) != 1 {
		t.Fatal("segmentation", err)
	}
	run := built.Runs[0]
	page, err := buildRaidPage(run, logfmt.ParseReport{}, nil, c)
	if err != nil {
		t.Fatal(err)
	}
	if page.Trash != 1 || page.Players != 2 || len(page.Ranked)+len(page.Provisional)+len(page.Unscored) != 2 || len(page.Deaths) != 0 {
		t.Fatalf("page players=%d deaths=%d; trash-only member is not a night player", page.Players, len(page.Deaths))
	}
	var doc struct {
		Players map[string]json.RawMessage
		Fights  []json.RawMessage
	}
	if err := json.Unmarshal(page.NightFile.Bytes, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Players) != 2 || len(doc.Fights) != 3 {
		t.Fatal("flags-only replacement missing or outsiders-only fight retained")
	}
}
