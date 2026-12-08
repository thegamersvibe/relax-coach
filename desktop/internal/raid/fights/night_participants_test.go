package fights

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestNightParticipantsFollowBossEvidence(t *testing.T) {
	for _, snapshot := range []bool{false, true} {
		for _, bossFirst := range []bool{false, true} {
			for _, detailed := range []bool{false, true} {
				t.Run(fmt.Sprintf("snapshot=%v/bossFirst=%v/detail=%v", snapshot, bossFirst, detailed), func(t *testing.T) {
					member := modeltest.Player("InventedNightMember-Example")
					absent := modeltest.Player("InventedAbsentMember-Example")
					visitor := modeltest.Player("InventedNightVisitor-Example")
					companion := modeltest.Pet("InventedNightCompanion", member)
					outsidePet := modeltest.Pet("InventedOutsideCompanion", visitor)
					bossAt, trashAt := int64(100000), int64(200000)
					if !bossFirst {
						bossAt, trashAt = trashAt, bossAt
					}
					start, end := modeltest.Encounter(model.Encounter{ID: 7, Name: giant.Name, InstanceID: model.Some(43), GroupSize: 10, Success: model.Some(1), FightMs: model.Some(1000)}, bossAt, bossAt+1000)
					bossEvents := []model.Event{start, modeltest.At(bossAt + 1).Info(model.Combatant{PlayerID: absent.ID}).Build()}
					if snapshot {
						bossEvents = append(bossEvents, modeltest.At(bossAt+2).Info(model.Combatant{PlayerID: member.ID}).Build())
					} else {
						flagged := member
						flagged.Flags = 0x514
						bossEvents = append(bossEvents, modeltest.At(bossAt+2).Src(flagged).Dst(giant).Damage(1, -1).Build())
					}
					bossEvents = append(bossEvents, modeltest.At(bossAt+3).Src(visitor).Dst(giant).Damage(9999, -1).Build(), end)
					flaggedVisitor := visitor
					flaggedVisitor.Flags = 0x514 // Trash evidence cannot establish night membership.
					trashEvents := []model.Event{
						modeltest.At(trashAt).Src(member).Dst(giant).Damage(11, -1).Build(),
						modeltest.At(trashAt + 1).Info(model.Combatant{PlayerID: visitor.ID}).Build(),
						modeltest.At(trashAt+2).Src(flaggedVisitor).Dst(giant).Damage(9999, -1).Build(),
						modeltest.At(trashAt + 3).Dst(member).Died(0).Build(),
						modeltest.At(trashAt + 4).Dst(visitor).Died(0).Build(),
						// A separate fight has only pets; only the qualified owner is added.
						modeltest.At(trashAt+20000).Src(companion).Dst(giant).Damage(37, -1).Build(),
						modeltest.At(trashAt+20001).Src(outsidePet).Dst(giant).Damage(9999, -1).Build(),
						// Repeated sightings do not rescue an outsider-only fight.
						modeltest.At(trashAt+40000).Src(visitor).Dst(giant).Damage(9999, -1).Build(),
					}
					events := []model.Event{modeltest.At(0).Zone(43, "Invented Night", 1).Build()}
					if bossFirst {
						events = append(events, bossEvents...)
						events = append(events, trashEvents...)
					} else {
						events = append(events, trashEvents...)
						events = append(events, bossEvents...)
					}
					otherStart, otherEnd := modeltest.Encounter(model.Encounter{ID: 8, Name: giant.Name, InstanceID: model.Some(43), GroupSize: 10, Success: model.Some(1), FightMs: model.Some(1000)}, 300000, 301000)
					events = append(events, otherStart, modeltest.At(300001).Src(member).Dst(giant).Damage(11, -1).Build(), modeltest.At(300002).Src(visitor).Dst(giant).Damage(9999, -1).Build(), otherEnd)
					p := params()
					if !detailed {
						p.DetailsFor = nil
					}
					built := build(t, events, p)
					if detailed {
						if msg := streamParity(events, p, deepCopy(built), nil); msg != "" {
							t.Fatal(msg)
						}
					}
					run := only(t, built)
					if run.Kind != model.RunRaid || len(run.Roster) != 2 || len(run.Fights) != 5 {
						t.Fatalf("kind=%v roster=%d fights=%d", run.Kind, len(run.Roster), len(run.Fights))
					}
					for i, f := range run.Fights {
						want := 1
						if f.EncounterID == 7 {
							want = 2
						} else if f.StartMs == trashAt+40000 {
							want = 0
						}
						if len(f.Players) != want {
							t.Fatalf("boss=%v start=%d participants=%d want=%d", f.Boss, f.StartMs, len(f.Players), want)
						}
						for _, a := range f.Players {
							if a.ID == visitor.ID || !f.Boss && a.ID != member.ID {
								t.Fatal("outsider or absent member projected into fight")
							}
						}
						if f.StartMs == trashAt && f.ObservedGroupSize != 1 {
							t.Fatal("night membership changed fight-local admission evidence")
						}
						if !detailed {
							if len(f.Events) != 0 {
								t.Fatal("index retained events")
							}
							continue
						}
						d := run.Details[i]
						if d.Timelines[visitor.ID] != nil || len(d.Timelines) != want {
							t.Fatal("timeline membership differs from fight")
						}
						if f.StartMs == trashAt && len(d.Timelines[member.ID].Deaths) != 1 {
							t.Fatal("unflagged night member's trash death lost")
						}
						if f.StartMs == trashAt+20000 && d.Timelines[member.ID].DamageDone != 37 {
							t.Fatal("qualified pet owner's output lost")
						}
					}
				})
			}
		}
	}
}

func TestTrashOnlyRunKeepsExistingNonNightPolicy(t *testing.T) {
	member := groupPlayer("InventedTrashOnlyControl-Example")
	events := []model.Event{modeltest.At(0).Zone(43, "Invented Night", 1).Build(), modeltest.At(100000).Src(member).Dst(giant).Damage(11, -1).Build()}
	run := only(t, build(t, events, params()))
	if run.Kind != model.RunUnknown || len(run.Roster) != 1 || len(run.Fights[0].Players) != 1 {
		t.Fatal("trash-only run changed admission or lost its local non-night participant")
	}
}
