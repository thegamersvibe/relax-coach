package raidworker

// Review of #166 at 69e98c7, item 2: a pet's saved owner went stale. Two
// sessions 5 minutes apart with no player in common; at 61,600 ms a pet's
// advanced block names session A's player as its owner, and right after
// B's ENCOUNTER_START (301,000 ms) the same unit's block names a non-player
// owner (the zero GUID or a creature). The old owner confirmed B as A's
// /reload, so one night held both bosses and both deaths.

import (
	"bytes"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// petOwnerLog is session A (tailDeathLog with no exit) with the pet's hit
// naming A's player at 61,600 ms, then session B (otherSession 5 minutes
// on, its own boss) with the same pet's hit naming owner right after B's
// ENCOUNTER_START.
func petOwnerLog(t *testing.T, owner string) []byte {
	t.Helper()
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	pet := model.Actor{ID: "Pet-0-0-0-9-800004-00000002", Name: "TestPet", Flags: 0x1111}
	petHit := func(ms int64, boss, owner string) []byte {
		var b bytes.Buffer
		f := append(fixture.Actor(pet), fixture.Actor(model.Actor{ID: boss, Name: "Practice Keeper", Flags: 0xa48})...)
		f = append(f, "900001", fixture.Text("Practice Bolt"), "0x4")
		f = append(f, fixture.Advanced(model.Event{InfoUnit: pet.ID, InfoOwnerID: owner, HP: model.Some(900), HPMax: model.Some(1000)})...)
		f = append(f, "50", "50", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, "SPELL_DAMAGE", f...); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	base := tailDeathLog(t, true)
	raw := bytes.TrimSuffix(base, zoneExitLine(t, base, "Synthetic Town"))
	raw = append(raw, petHit(61600, "Creature-0-0-0-0-700001-00000001", "Player-999-FA001ABC")...)
	b := otherSession(t, 5*time.Minute, true)
	b = bytes.ReplaceAll(b, []byte("700001"), []byte("700002"))
	for _, l := range bytes.SplitAfter(b, []byte{'\n'}) {
		raw = append(raw, l...)
		if bytes.Contains(l, []byte(" ENCOUNTER_START,")) {
			raw = append(raw, petHit(301000, "Creature-0-0-0-0-700002-00000001", owner)...)
		}
	}
	return raw
}

// Each session publishes its own night with its own death, as on main
// 0a80e40: a block naming a non-player owner clears the pet's saved owner,
// so the pet names nobody. Control: B's player as the new owner is a
// stranger to A, and the sessions stay apart.
func TestPetOwnerClearedAfterReloadSplits(t *testing.T) {
	for _, tc := range []struct{ name, owner string }{
		{"zero-owner", "0000000000000000"},
		{"creature-owner", "Creature-0-0-0-0-700002-00000001"},
		{"control-other-player", "Player-999-FA002ABC"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := publishNights(t, petOwnerLog(t, tc.owner))
			if len(got) != 2 {
				t.Fatalf("nights=%d %+v want 2", len(got), got)
			}
			for i, n := range got {
				if n.source != 1 || n.draft != 1 || n.trim != nil || n.merged != 1 || n.starts != 1 || n.finis != 1 {
					t.Fatalf("night %d: %+v want its one death published", i, n)
				}
			}
		})
	}
}
