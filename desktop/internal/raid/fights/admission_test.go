package fights

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Invented GUIDs only. Flags deliberately include MINE, PARTY and RAID.
func admissionPlayers(first, count int) []model.Actor {
	var out []model.Actor
	for i := first; i < first+count; i++ {
		flags := uint32(0x514)
		if i == 0 {
			flags = 0x511
		} else if i < 5 {
			flags = 0x512
		}
		out = append(out, model.Actor{ID: fmt.Sprintf("Player-9999-%08X", i+1), Name: fmt.Sprintf("InventedMember%02d-Example", i+1), Flags: flags})
	}
	return out
}

func admissionEncounter(at, reported int64, actors []model.Actor, snapshots []string, destination bool) []model.Event {
	start, end := modeltest.Encounter(model.Encounter{ID: 7, Name: "Invented Encounter", InstanceID: model.Some(99), GroupSize: reported, Success: model.Some(1), FightMs: model.Some(1)}, at, at+1)
	es := []model.Event{start}
	for _, id := range snapshots {
		es = append(es, model.Event{Kind: model.CombatantInfo, TimeMs: at, Info: &model.Combatant{PlayerID: id}})
	}
	for _, a := range actors {
		e := model.Event{Kind: model.AuraRemoved, TimeMs: at, Src: a, Dst: giant}
		if destination {
			e.Src, e.Dst = giant, a
		}
		es = append(es, e)
	}
	return append(es, end)
}

func checkAdmission(t *testing.T, es []model.Event, wantSize int64, wantKind model.RunKind, reported []int) {
	t.Helper()
	// Admission must survive releasing the events in index-only mode.
	for _, detail := range []bool{false, true} {
		p := params()
		if !detail {
			p.DetailsFor = nil
		}
		classify := p.InstanceKind
		var gotSize int64
		p.InstanceKind = func(id, size int64) (model.RunKind, bool) { gotSize = size; return classify(id, size) }
		r := only(t, build(t, es, p))
		if gotSize != wantSize || r.Kind != wantKind || r.Listed {
			t.Fatalf("detail=%v size=%d kind=%v listed=%v; want size=%d kind=%v", detail, gotSize, r.Kind, r.Listed, wantSize, wantKind)
		}
		if len(r.Fights) != len(reported) {
			t.Fatalf("fights=%d want=%d", len(r.Fights), len(reported))
		}
		for i, f := range r.Fights {
			if f.GroupSize != reported[i] {
				t.Fatalf("raw reported size changed: fight=%d size=%d want=%d", i, f.GroupSize, reported[i])
			}
			if !detail && len(f.Events) != 0 {
				t.Fatal("index-only events retained")
			}
		}
	}
}

func TestObservedAdmissionActors(t *testing.T) {
	for _, destination := range []bool{false, true} {
		t.Run(fmt.Sprintf("destination-%v", destination), func(t *testing.T) {
			checkAdmission(t, admissionEncounter(1000, 5, admissionPlayers(0, 10), nil, destination), 10, model.RunRaid, []int{5})
		})
	}
}

func TestObservedAdmissionCombatants(t *testing.T) {
	var ids []string
	for _, a := range admissionPlayers(0, 10) {
		ids = append(ids, a.ID)
	}
	// A one-millisecond fight with no source/destination actions still has a roster.
	checkAdmission(t, admissionEncounter(1000, 5, nil, ids, false), 10, model.RunRaid, []int{5})
	// Union, not addition or max of the two separate counts: five shared, one new.
	checkAdmission(t, admissionEncounter(1000, 5, admissionPlayers(0, 5), ids[:6], false), 6, model.RunRaid, []int{5})
}

func TestObservedAdmissionExcludesOutsidersAndPets(t *testing.T) {
	group := admissionPlayers(0, 5)
	extra := []model.Actor{
		{ID: "Player-9999-00000010", Flags: 0x528}, // outsider aura source
		{ID: "Player-9999-00000011", Flags: 0x500}, // no affiliation
		{ID: "Pet-0-1-99-1-81-00000001", Flags: 0x1111, OwnerID: "Player-9999-00000012"},
		{ID: "Creature-0-1-99-1-81-00000002", Flags: 0x2114}, // group guardian
		{ID: "Creature-0-1-99-1-81-00000003", Flags: 0x514},  // player-type flags, not a player GUID
	}
	for _, destination := range []bool{false, true} {
		actors := append(append([]model.Actor{}, group...), extra...)
		checkAdmission(t, admissionEncounter(1000, 5, actors, nil, destination), 5, model.RunUnknown, []int{5})
	}
	// Repeated actor rows and duplicate/invalid snapshots cannot inflate a set.
	actors := append(append([]model.Actor{}, group...), group...)
	var ids []string
	for _, a := range group {
		ids = append(ids, a.ID, a.ID)
	}
	ids = append(ids, extra[2].ID, extra[3].ID, "")
	checkAdmission(t, admissionEncounter(1000, 5, actors, ids, false), 5, model.RunUnknown, []int{5})
}

func TestObservedAdmissionMindControlledPlayer(t *testing.T) {
	for _, flags := range []uint32{0x1254, 0x2254} { // NPC-controlled, pet/guardian type; still a group Player GUID
		group := admissionPlayers(0, 6)
		group[5].Flags, group[5].OwnerID = flags, group[0].ID
		checkAdmission(t, admissionEncounter(1000, 5, group, nil, false), 6, model.RunRaid, []int{5})
	}
}

func TestObservedAdmissionPerFight(t *testing.T) {
	// Two five-player groups plus a replacement across pulls are not a ten-player raid.
	var es []model.Event
	for i, first := range []int{0, 5, 1} {
		es = append(es, admissionEncounter(int64(1000+i*10000), 5, admissionPlayers(first, 5), nil, false)...)
	}
	checkAdmission(t, es, 5, model.RunUnknown, []int{5, 5, 5})
	// An actual larger fight admits the run; smaller later pulls do not erase it.
	es = append(es, admissionEncounter(40000, 5, admissionPlayers(10, 6), nil, false)...)
	checkAdmission(t, es, 6, model.RunRaid, []int{5, 5, 5, 5})
}

func TestObservedAdmissionPreservesReportedSize(t *testing.T) {
	checkAdmission(t, admissionEncounter(1000, 10, admissionPlayers(0, 2), nil, false), 10, model.RunRaid, []int{10})
}
