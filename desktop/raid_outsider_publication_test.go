package main

import (
	"encoding/json"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestRaidNightOutsiderPublicationGuards(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"outsider-only-wipe", "outsider-first-wipe", "outsider-pet", "no-proved-member"} {
		t.Run(scenario, func(t *testing.T) {
			members := []model.Actor{admissionReviewActor(0), admissionReviewActor(1)}
			outsider := admissionReviewActor(2)
			outsider.Flags = 0x518
			npc := mt.Creature("Invented Publication Construct", 987)
			companion := mt.Pet("Invented Outside Companion", outsider)
			companion.Flags = 0x1114
			success := int64(1)
			if scenario == "outsider-first-wipe" || scenario == "no-proved-member" {
				success = 0
			}
			if scenario == "no-proved-member" {
				members[0].Flags, members[1].Flags = 0x518, 0x528
			}
			start, end := mt.Encounter(model.Encounter{ID: 987, Name: npc.Name, GroupSize: 10, InstanceID: model.Some(99), Success: model.Some(success), FightMs: model.Some(60000)}, 100000, 160000)
			events := []model.Event{start,
				mt.At(101000).Src(members[0]).Dst(npc).Damage(100, -1).Build(),
				mt.At(101001).Src(members[1]).Dst(npc).Damage(100, -1).Build(),
				mt.At(102000).Src(companion).Dst(npc).Damage(99999, -1).Build(),
			}
			if success == 0 {
				events = append(events,
					mt.At(103000).Dst(outsider).Died(0).Build(),
					mt.At(104000).Dst(members[0]).Died(0).Build(),
					mt.At(105000).Dst(members[1]).Died(0).Build())
			}
			events = append(events, end)
			if scenario == "outsider-only-wipe" {
				outsideStart, outsideEnd := mt.Encounter(model.Encounter{ID: 988, Name: npc.Name, GroupSize: 10, InstanceID: model.Some(99), Success: model.Some(0), FightMs: model.Some(60000)}, 200000, 260000)
				events = append(events, outsideStart,
					mt.At(201000).Src(outsider).Dst(npc).Damage(99999, -1).Build(),
					mt.At(202000).Dst(outsider).Died(0).Build(), outsideEnd)
			}
			p := raidFightParams(c)
			p.DetailsFor = func(model.Fight) bool { return true }
			built, err := fights.Build(events, p)
			if err != nil || len(built.Runs) != 1 {
				t.Fatal("segmentation", err)
			}
			run := built.Runs[0]
			page, err := buildRaidPage(run, logfmt.ParseReport{}, nil, c)
			if err != nil || page.NightFileError != "" {
				t.Fatal("page publication refused", err, page.NightFileError)
			}
			if scenario == "no-proved-member" {
				if page.Players != 0 || len(page.Ranked)+len(page.Provisional)+len(page.Unscored) != 0 || len(page.NightFile.Bytes) != 0 || len(page.Deaths) != 0 || len(page.Wipes) != 0 {
					t.Fatal("night without boss-proved membership published rows, deaths or wipes")
				}
				return
			}
			wantDeaths, wantWipes := 0, 0
			if scenario == "outsider-first-wipe" {
				wantDeaths, wantWipes = 2, 1
			}
			if page.Players != 2 || page.Bosses != 1 || len(page.Deaths) != wantDeaths || len(page.Wipes) != wantWipes {
				t.Fatalf("players=%d bosses=%d deaths=%d wipes=%d", page.Players, page.Bosses, len(page.Deaths), len(page.Wipes))
			}
			if wantWipes == 1 && (page.Wipes[0].First.Player != members[0].Name || len(page.Wipes[0].Following) != 1) {
				t.Fatal("outsider first death corrupted the member wipe summary")
			}
			var doc struct {
				Players map[string]struct{ Deaths []json.RawMessage }
				Fights  []json.RawMessage
				Wipes   []json.RawMessage
			}
			if err := json.Unmarshal(page.NightFile.Bytes, &doc); err != nil {
				t.Fatal(err)
			}
			deaths := 0
			for name, player := range doc.Players {
				if name != members[0].Name && name != members[1].Name {
					t.Fatal("outsider or pet published as a night player")
				}
				deaths += len(player.Deaths)
			}
			if len(doc.Players) != 2 || len(doc.Fights) != 1 || deaths != wantDeaths || len(doc.Wipes) != wantWipes {
				t.Fatal("canonical night retained an outsider fight, death, wipe or pet row")
			}
		})
	}
}
