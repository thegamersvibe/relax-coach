package fights

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestParticipantsRequireFightLocalMembership(t *testing.T) {
	member := modeltest.Player("InventedMember-Example")
	member.Flags = 0x514
	visitor := modeltest.Player("InventedVisitor-Example") // friendly healing alone is not membership
	petOwner := modeltest.Player("InventedPetOwner-Example")
	companion := modeltest.Pet("InventedCompanion", petOwner)
	companion.Flags = 0x1114
	for _, detailed := range []bool{false, true} {
		p := params()
		if !detailed {
			p.DetailsFor = nil
		}
		es := admissionEncounter(1000, 10, []model.Actor{member}, nil, false)
		es = append(es[:len(es)-1],
			modeltest.At(1000).Src(visitor).Dst(member).Heal(1000, 0).Build(),
			modeltest.At(1000).Src(companion).Dst(giant).Damage(1000, -1).Build(),
			modeltest.At(1000).Dst(visitor).Died(0).Build(), es[len(es)-1])
		// A later boss's unrelated snapshot cannot admit an unqualified owner.
		snapshotOnly := modeltest.Player("InventedSnapshotOnly-Example")
		es = append(es, admissionEncounter(10000, 10, nil, []string{snapshotOnly.ID}, false)...)
		r := only(t, build(t, es, p))
		f := r.Fights[0]
		if len(f.Players) != 1 || f.Players[0].ID != member.ID || f.ObservedGroupSize != 1 {
			t.Fatalf("detail=%v: participants=%v observed=%d", detailed, f.Players, f.ObservedGroupSize)
		}
		if len(r.Fights[1].Players) != 1 || r.Fights[1].Players[0].ID != snapshotOnly.ID {
			t.Fatal("snapshot-only participant lost")
		}
		if detailed && (r.Details[0].Timelines[visitor.ID] != nil || r.Details[0].Timelines[petOwner.ID] != nil) {
			t.Fatal("outsider has a timeline or death row")
		}
	}
}

func TestParticipantsFlagsSurviveLaterSightingsWithoutAdvancedLogging(t *testing.T) {
	members := admissionPlayers(0, 3)
	for _, slot := range []string{"source", "destination", "caster"} {
		t.Run(slot, func(t *testing.T) {
			es := []model.Event{{Kind: model.Header, Raw: []string{"22", "ADVANCED_LOG_ENABLED", "0"}}}
			for i, a := range members {
				at := int64(1000 + i*10000)
				pull := admissionEncounter(at, 10, nil, nil, false)
				e := model.Event{TimeMs: at, Kind: model.Absorb}
				switch slot {
				case "source":
					e.Src = a
				case "destination":
					e.Dst = a
				case "caster":
					e.Caster = a
				}
				unflagged := a
				unflagged.Flags = 0
				es = append(es, pull[0], e, model.Event{TimeMs: at, Kind: model.AuraRemoved, Src: unflagged}, pull[1])
			}
			for _, detailed := range []bool{false, true} {
				p := params()
				if !detailed {
					p.DetailsFor = nil
				}
				r := only(t, build(t, es, p))
				if r.Advanced || len(r.Roster) != len(members) {
					t.Fatal("flags-only replacement roster lost")
				}
				for i, f := range r.Fights {
					if len(f.Combatants) != 0 || len(f.Players) != 1 || f.Players[0].ID != members[i].ID || f.ObservedGroupSize != 1 {
						t.Fatalf("fight %d borrowed another fight's membership", i)
					}
				}
			}
		})
	}
}

func TestParticipantsPetCreditRequiresQualifiedOwner(t *testing.T) {
	members := admissionPlayers(0, 2)
	companion := modeltest.Pet("InventedQualifiedCompanion", members[0])
	es := admissionEncounter(1000, 10, members, nil, false)
	es = append(es[:len(es)-1], modeltest.At(1000).Src(companion).Dst(giant).Damage(37, -1).Build(), es[len(es)-1])
	r := only(t, build(t, es, params()))
	if !reflect.DeepEqual(r.Fights[0].Owners, map[string]string{companion.ID: members[0].ID}) || r.Details[0].Timelines[members[0].ID].DamageDone != 37 {
		t.Fatal("qualified owner's pet credit lost")
	}
}
