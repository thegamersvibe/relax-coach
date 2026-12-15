package raidworker

// Review of #166 (pre-review A): /reload, zone and pet probes, synthetic
// only. Each published night must equal main 0a80e40's, or be refused.

import (
	"fmt"
	"strings"
	"testing"
)

func aRequireOne(t *testing.T, kind string, fights, deaths int, bosses int64) {
	t.Helper()
	got := aPublish(t, aRaw(t, kind))
	if len(got) != 1 {
		t.Fatalf("%s: published nights=%d %+v, want one", kind, len(got), got)
	}
	n := got[0]
	if n.Status != "published" || n.Fights != fights || n.SourceDeaths != deaths || n.DraftDeaths != deaths || n.Bosses != bosses || n.Trim != "" || n.RunError != "" || n.Merged != 1 || n.Starts != 1 || n.Finishes != 1 {
		t.Fatalf("%s: %+v, want published fights=%d bosses=%d source/draft deaths=%d with no guard refusal", kind, n, fights, bosses, deaths)
	}
}

// The group is unchanged. A new player's noncombat sighting cannot alone
// expire a combat evidence window and discard this group's earlier deaths.
func TestANonCombatSightingsKeepEarlierTrashDeath(t *testing.T) {
	for _, kind := range []string{"new_cast_10s", "new_cast_10001ms", "new_info_10001ms", "new_death_10001ms"} {
		t.Run(kind, func(t *testing.T) { aRequireOne(t, kind, 3, 2, 1) })
	}
}

// Empty intermediate state changes supply no contrary roster. The next
// pull supplies the positive proof that these are the same players.
func TestAIdleBoundariesKeepEarlierTrashDeath(t *testing.T) {
	for _, kind := range []string{"idle_double_reload", "outdoor_and_back"} {
		t.Run(kind, func(t *testing.T) { aRequireOne(t, kind, 3, 2, 1) })
	}
}

// Ownership proven by a summon or a player-owned parent is real ownership,
// not an empty roster. The second boss must remain in the published night.
func TestAProvenPetOwnersKeepSecondBoss(t *testing.T) {
	original := aPetUnit
	defer func() { aPetUnit = original }()
	for _, unit := range []string{"Pet", "Creature", "Vehicle"} {
		aPetUnit = original
		aPetUnit.ID = strings.Replace(original.ID, "Creature-", unit+"-", 1)
		for _, kind := range []string{"advanced_pet_only_control", "summon_pet_only_eof", "chain_pet_only_eof"} {
			t.Run(fmt.Sprintf("%s/%s", unit, kind), func(t *testing.T) { aRequireOne(t, kind, 2, 1, 2) })
		}
	}
}

// App publication is checked separately from worker refusal: a safe worker
// refusal must not be described as publishing the incorrectly merged night.
func TestAClosedRunsDoNotLeakPetJoinEvidence(t *testing.T) {
	got := aPublish(t, aRaw(t, "owner_crosses_closed_run"))
	t.Logf("A_APP_AND_WORKER %+v", got)
	if len(got) != 3 {
		t.Fatalf("app published %d nights: %+v; want 3 independent nights", len(got), got)
	}
	for _, n := range got {
		if n.Status != "published" || n.Bosses != 1 || n.SourceDeaths != 1 || n.DraftDeaths != 1 || n.Finishes != 1 || n.Trim != "" {
			t.Fatalf("independent night changed: %+v", n)
		}
	}
}
