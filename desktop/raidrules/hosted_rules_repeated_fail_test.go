package raidrules

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// failCommitOnce makes the store's final rename (the commit record naming the
// new pair) fail, after the legacy file was replaced: store B fails at its
// last step.
func failCommitOnce(t *testing.T, dir string, raw []byte) {
	t.Helper()
	old, oldDelay := renameFile, renameRetryDelay
	legacyDone := false
	renameFile = func(from, to string) error {
		if legacyDone && filepath.Base(to) == hostedRulesCommitName {
			return errInjected
		}
		if err := old(from, to); err != nil {
			return err
		}
		if filepath.Base(to) == hostedRulesName {
			legacyDone = true
		}
		return nil
	}
	renameRetryDelay = time.Millisecond
	if _, err := StoreHostedRules(dir, raw); err == nil {
		t.Fatal("control: store B succeeded with its commit failing")
	}
	renameFile, renameRetryDelay = old, oldDelay
	assertCommittedRevision4(t, "after store B", dir)
}

// errCrash stands for the process stopping in the middle of a store.
type errCrash struct{}

// Follow-up to review round 4: two failed stores in a row. Store B fails at
// its final rename (the legacy file is already B's), then store C fails at
// its legacy rename (the file is held) or the process stops there. The last
// committed rules (revision 4, Boiling Water 0.5) and their tag keep scoring
// through both, and the next store that succeeds scores its revision.
// B and C are revisions 5 and 6, so C's legacy file differs from B's.
// Store B's failure is set up once; each case starts from a copy of the
// folder it left (each store is two full rules loads, slow under -race).
func TestHostedRulesRepeatedFailedStoresKeepTheCommittedRevision(t *testing.T) {
	afterB := storedRevision4(t)
	failCommitOnce(t, afterB, revision5(t, "with-avoidable.json"))
	files, err := folderFiles(afterB)
	if err != nil {
		t.Fatal(err)
	}
	for _, crash := range []bool{false, true} {
		label := map[bool]string{false: "C's legacy rename fails", true: "C stops at its legacy rename"}[crash]
		dir := copiedFolder(t, files)
		// C is another revision (6), so its legacy file differs from B's.
		c := bytes.Replace(revision5(t, "with-avoidable.json"), []byte(`"revision": 5,`), []byte(`"revision": 6,`), 1)
		old, oldDelay := renameFile, renameRetryDelay
		renameFile = func(from, to string) error {
			if filepath.Base(to) == hostedRulesName {
				if crash {
					panic(errCrash{})
				}
				return errInjected
			}
			return old(from, to)
		}
		renameRetryDelay = time.Millisecond
		func() {
			defer func() {
				if r := recover(); r != nil {
					if _, ok := r.(errCrash); !ok {
						panic(r)
					}
				}
			}()
			if _, err := StoreHostedRules(dir, c); err == nil {
				t.Errorf("%s: store C succeeded", label)
			}
		}()
		renameFile, renameRetryDelay = old, oldDelay
		assertCommittedRevision4(t, label, dir)
		if _, err := StoreHostedRules(dir, c); err != nil {
			t.Fatalf("%s: the next store: %v", label, err)
		}
		next := loaded(t, dir)
		if got := next.RulesSource().Revision; got != 6 {
			t.Errorf("%s: after the next store: revision %d, want 6", label, got)
		}
		if _, err := os.Stat(filepath.Join(dir, hostedRulesName)); err != nil {
			t.Fatal(err)
		}
	}
}
