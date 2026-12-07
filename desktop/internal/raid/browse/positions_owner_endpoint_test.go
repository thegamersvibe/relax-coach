package browse

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// A unit owned or summoned by an NPC is an NPC: only the engine's resolved
// ownership (Owners: player-rooted, Unowned: pet-type evidence) or a Pet- GUID
// makes a pet. Raw owner fields naming an NPC must not, so such units also use
// the enemy budget, not the pet budget.
func TestPositionsNPCOwnedCreatureIsEnemy(t *testing.T) {
	p, npc := mt.Player("Synthetic Scout"), mt.Creature("Practice Summoner", 90)
	pet, stray := mt.Creature("Practice Companion", 91), mt.Creature("Practice Stray", 92)
	f := model.Fight{ID: "start:1", EndMs: 3000, Players: []model.Actor{p}, Owners: map[string]string{pet.ID: p.ID}, Unowned: []string{stray.ID}}
	f.Events = append(f.Events, positionEvent(100, pet, p, pet.ID, 100, 100), positionEvent(100, stray, p, stray.ID, 120, 120))
	for i := 0; i < 31; i++ {
		add := mt.Creature(fmt.Sprintf("Practice Minion %02d", i), int64(200+i))
		add.OwnerID = npc.ID // source owner field names the NPC
		e := positionEvent(int64(100+i), add, p, add.ID, int64(200+i), 200)
		e.InfoOwnerID = npc.ID // advanced owner field names the NPC as well
		f.Events = append(f.Events, e)
	}
	got, _ := readPositions(t, Night{Players: f.Players}, f)
	kinds := map[string]int{}
	for _, tr := range got.Tracks {
		kinds[tr.Kind]++
		switch *tr.Name {
		case pet.Name, stray.Name:
			if tr.Kind != "pet" {
				t.Fatalf("%s kind=%q; want pet", *tr.Name, tr.Kind)
			}
		default:
			if tr.Kind != "enemy" {
				t.Fatalf("NPC-owned %s kind=%q; want enemy", *tr.Name, tr.Kind)
			}
		}
	}
	if !reflect.DeepEqual(kinds, map[string]int{"pet": 2, "enemy": 30}) || !got.Truncated {
		t.Fatalf("kinds=%v truncated=%v; want 2 pets, 30 enemies (enemy cap), truncated", kinds, got.Truncated)
	}
}

// A fight with nothing to place is skipped even when its span exceeds the step
// cap; it must not refuse the lane and erase the other fights' positions.
func TestPositionsCoordinateFreeLongFightSkipsOnlyThatFight(t *testing.T) {
	const cap = 1048576
	p, outsider := mt.Player("Synthetic Scout"), mt.Player("Synthetic Visitor")
	positioned := model.Fight{ID: "start:1", EndMs: 3000, Players: []model.Actor{p}, Events: []model.Event{
		positionEvent(100, p, p, p.ID, 100, 100),
	}}
	for name, tail := range map[string][]model.Event{
		"no coordinates": {{TimeMs: int64(cap)*1000 + 1, Kind: model.Other}},
		// Past the endpoint, but for a unit that is never placed (not in this
		// night's roster): still nothing eligible was clipped.
		"ineligible late coordinate": {positionEvent(int64(cap)*1000+1, outsider, outsider, outsider.ID, 100, 100)},
	} {
		t.Run(name, func(t *testing.T) {
			empty := model.Fight{ID: "start:2", StartMs: 0, EndMs: 4000, Players: []model.Actor{p}, Events: tail}
			out, err := (Positions{}).Write(Night{Players: []model.Actor{p}}, []model.Fight{positioned, empty})
			if err != nil || len(out) != 1 || out[0].FightID != positioned.ID {
				t.Fatalf("objects=%d err=%v; want only %s, nil", len(out), err, positioned.ID)
			}
		})
	}
	// The documented refusal stays: eligible positions only past the prefix.
	late := model.Fight{ID: "start:2", Players: []model.Actor{p}, Events: []model.Event{positionEvent(int64(cap)*1000+1, p, p, p.ID, 100, 100)}}
	if out, err := (Positions{}).Write(Night{Players: []model.Actor{p}}, []model.Fight{positioned, late}); err == nil || len(out) != 0 {
		t.Fatal("unrepresentable late-only track escaped the step cap")
	}
}

// Positions.Write keeps a death exactly at the clipped endpoint (with the last
// retained observation) and drops one a millisecond later.
func TestPositionsWriteDeathAtStepCapEndpoint(t *testing.T) {
	const cap = 1048576
	end := int64(cap) * 1000
	p := mt.Player("Synthetic Scout")
	for _, tc := range []struct {
		at     int64
		deaths int
	}{{end, 1}, {end + 1, 0}} {
		t.Run(fmt.Sprint(tc.at-end), func(t *testing.T) {
			f := model.Fight{ID: "start:1", Players: []model.Actor{p}, Events: []model.Event{
				positionEvent(end-1, p, p, p.ID, 100, 100),
				positionEvent(end, p, p, p.ID, 9999, 9999), // at the endpoint: never retained
				mt.At(tc.at).Dst(p).Died(0).Build(),
				{TimeMs: end + 2, Kind: model.Other},
			}}
			got, _ := readPositions(t, Night{Players: f.Players}, f)
			if got.Steps != cap || !got.Truncated || got.Tracks[0].From != cap-1 || len(got.Deaths) != tc.deaths {
				t.Fatalf("steps=%d truncated=%v from=%d deaths=%+v; want %d death(s)", got.Steps, got.Truncated, got.Tracks[0].From, got.Deaths, tc.deaths)
			}
			if tc.deaths == 1 {
				if d := got.Deaths[0]; d.AtMs != end || d.AgeMs != 1 || d.X != 0 || d.Y != 0 {
					t.Fatalf("endpoint death used a clipped observation: %+v", d)
				}
			}
		})
	}
}
