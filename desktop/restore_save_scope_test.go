package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Reproduces the review's SO3 case: a hash-valid unrelated save in the account
// SavedVariables layout is not evidence that 1.9.0 could have quarantined it.
func TestSO3RestoreForeignSaveName(t *testing.T) {
	game := restoreFixture(t)
	run := "20261201T120000Z"
	src := "WTF/Account/SyntheticAccount/SavedVariables/UnrelatedAddon.lua"
	dst := "RelaxCoachRetired/" + run + "/" + src
	addonPut(t, game, dst, "foreign settings")
	restoreDocument(t, game, run, "manifest.json", src)
	before := addonTreeHashes(t, game)
	r := restoreGame(context.Background(), game, restoreClosed)
	if r.Restored != 0 || len(r.Blocked) != 1 || !strings.Contains(r.notice(), "unexpected entry") {
		t.Fatalf("unexpected SavedVariables name was admitted: %+v notice=%q", r, r.notice())
	}
	if !reflect.DeepEqual(before, addonTreeHashes(t, game)) {
		t.Fatal("unexpected entry mutated the game or quarantine")
	}
}

func TestRestoreSavedVariableNameScope(t *testing.T) {
	for _, scope := range []string{"WTF/Account/Scope#1/SavedVariables/", "WTF/Account/Scope#1/Realm/Alpha/SavedVariables/"} {
		for _, name := range []string{"UnrelatedAddon.lua", "UnrelatedAddon.lua.bak", "ForeverCoach.lua", "RelaxRaid.lua", "RelaxQuestPlanner.lua", "Journey.lua", "relaxraiddb.lua", "RelaxRaidDBExtra.lua", "RelaxRaidDB.lua.lua", "RelaxRaidDB.bak", "RelaxRaidDB.lua.bak.bak"} {
			for _, journal := range []string{"manifest.json", "pending.json"} {
				t.Run(scope+name+"/"+journal, func(t *testing.T) {
					game := restoreFixture(t)
					run := "20261201T120000Z"
					src := scope + name
					dst := "RelaxCoachRetired/" + run + "/" + src
					addonPut(t, game, dst, "must stay retired")
					roots := []string{src}
					if journal == "manifest.json" {
						// A valid earlier group must not move before this rejection.
						addonPut(t, game, "RelaxCoachRetired/"+run+"/AddOns/ForeverCoach/Core.lua", "owned")
						roots = append(roots, "Interface/AddOns/ForeverCoach")
					}
					restoreDocument(t, game, run, journal, roots...)
					before := addonTreeHashes(t, game)
					r := restoreGame(context.Background(), game, restoreClosed)
					if r.Restored != 0 || len(r.Blocked) != 1 || !strings.Contains(r.notice(), "unexpected entry") {
						t.Fatalf("scope refusal missing: %+v notice=%q", r, r.notice())
					}
					if !reflect.DeepEqual(before, addonTreeHashes(t, game)) {
						t.Fatal("unexpected entry mutated files or journals")
					}
					restoreBytes(t, game, dst, "must stay retired")
					restoreMissing(t, game, src)
					restoreMissing(t, game, "RelaxCoachRetired/"+run+"/restored.json")
				})
			}
		}
	}
}

func TestRestorePublishedSavedVariableNames(t *testing.T) {
	for _, scope := range []string{"WTF/Account/Scope#1/SavedVariables/", "WTF/Account/Scope#1/Realm/Alpha/SavedVariables/"} {
		for _, stem := range []string{"ForeverCoachDB", "RelaxRaidDB", "RelaxRaidCharDB", "RelaxQuestPlannerDB", "Journey_Account", "Journey_Character"} {
			for _, suffix := range []string{".lua", ".lua.bak"} {
				t.Run(scope+stem+suffix, func(t *testing.T) {
					game := restoreFixture(t)
					run := "20261201T120000Z"
					src := scope + stem + suffix
					dst := "RelaxCoachRetired/" + run + "/" + src
					addonPut(t, game, dst, "exact recorded bytes")
					restoreDocument(t, game, run, "manifest.json", src)
					r := restoreGame(context.Background(), game, restoreClosed)
					if r.Restored != 1 || len(r.Blocked) != 0 {
						t.Fatalf("published name refused: %+v", r)
					}
					restoreBytes(t, game, src, "exact recorded bytes")
					restoreMissing(t, game, dst)
					if _, err := os.Stat(filepath.Join(game, "RelaxCoachRetired", run, "restored.json")); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
