package raidrules

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// Review round 3 blocker 2: the two cache files are one revision or no cache.
// A store that fails between its two renames, or a failed remove, never
// leaves a revision label scoring without its officers' weights.

var errInjected = errors.New("injected: the file is in use")

// failRenameTo makes every rename onto the cache file name fail for the rest
// of the test (a reader holding it open on Windows), after skip renames
// onto it succeeded.
func failRenameTo(t *testing.T, name string) {
	t.Helper()
	old, oldDelay := renameFile, renameRetryDelay
	renameFile = func(from, to string) error {
		if filepath.Base(to) == name {
			return errInjected
		}
		return old(from, to)
	}
	renameRetryDelay = time.Millisecond
	t.Cleanup(func() { renameFile, renameRetryDelay = old, oldDelay })
}

// revision5 is fixture name at revision 5 with Boiling Water at weight 1
// (when the fixture has the section), byte for byte otherwise.
func revision5(t *testing.T, name string) []byte {
	t.Helper()
	b := readerFixture(t, name)
	out := bytes.Replace(b, []byte(`"revision": 4,`), []byte(`"revision": 5,`), 1)
	out = bytes.Replace(out, []byte(`"weight": 0.5`), []byte(`"weight": 1`), 1)
	if bytes.Equal(out, b) {
		t.Fatal("fixture: no revision to bump")
	}
	return out
}

// loaded is the config this app scores with from dir's cache.
func loaded(t *testing.T, dir string) cfg.Config {
	t.Helper()
	c, err := cachedWithRules(embedded, nil, rulesAt(filepath.Join(dir, hostedRulesName)))()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// storedRevision4 is dir holding revision 4 with the section (Boiling Water
// at weight 0.5), checked as the control.
func storedRevision4(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := StoreHostedRules(dir, readerFixture(t, "with-avoidable.json")); err != nil {
		t.Fatal(err)
	}
	c := loaded(t, dir)
	if w, _ := c.AvoidableAdjustment(3345, 1328846); c.RulesSource().Revision != 4 || w != 0.5 {
		t.Fatalf("control: revision %d weight %v, want 4 and 0.5", c.RulesSource().Revision, w)
	}
	return dir
}

// Review round 4 blocker 3: the legacy file's rename fails (a reader holds it
// open on Windows). The store fails and the last committed rules keep
// scoring: revision 4 with Boiling Water at 0.5 and revision 4's tag, never
// the built-in rules and never revision 5 or 4 without its weights. The next
// download that succeeds scores revision 5.
func TestHostedRulesFailedLegacyRenameKeepsTheCommittedRevision(t *testing.T) {
	for _, next := range []string{"with-avoidable.json", "older-reader.json"} {
		dir := storedRevision4(t)
		failRenameTo(t, hostedRulesName)
		if _, err := StoreHostedRules(dir, revision5(t, next)); err == nil {
			t.Errorf("%s: the store succeeded with the legacy file held", next)
		}
		assertCommittedRevision4(t, next, dir)
		renameFile = os.Rename
		if _, err := StoreHostedRules(dir, revision5(t, next)); err != nil {
			t.Fatalf("%s: the next download: %v", next, err)
		}
		c := loaded(t, dir)
		if w, _ := c.AvoidableAdjustment(3345, 1328846); c.RulesSource().Revision != 5 || w != 1 {
			t.Errorf("%s: after the next download: revision %d weight %v, want 5 and 1", next, c.RulesSource().Revision, w)
		}
	}
}

// assertCommittedRevision4 checks that dir still scores the committed
// revision 4 (with-avoidable.json: Boiling Water at 0.5) with its tag.
func assertCommittedRevision4(t *testing.T, label, dir string) {
	t.Helper()
	c := loaded(t, dir)
	w, note := c.AvoidableAdjustment(3345, 1328846)
	if src := c.RulesSource(); !src.Hosted || src.Revision != 4 || w != 0.5 || note != "weight 0.5 set by officers" {
		t.Errorf("%s: %+v, Boiling Water %v %q; want the committed revision 4 with Boiling Water at 0.5", label, src, w, note)
	}
	if got, want := HostedRulesETag(dir), quotedHash(readerFixture(t, "with-avoidable.json")); got != want {
		t.Errorf("%s: tag %s, want the committed revision 4's %s", label, got, want)
	}
}

// Review round 4 blocker 2, the reviewer's Windows repros: the cache holds
// revision 4 with Boiling Water at 0.5 and a reader holds the legacy file
// open during the store. A same-revision document (the older-reader copy, or
// revision 4 with Boiling Water at 0.25) is not stored, and nothing of it
// scores: revision 4 at 0.5 with its tag keeps winning.
func TestHostedRulesHeldLegacyFileNeverActivatesTheStore(t *testing.T) {
	water25 := bytes.Replace(readerFixture(t, "with-avoidable.json"), []byte(`"weight": 0.5`), []byte(`"weight": 0.25`), 1)
	if bytes.Equal(water25, readerFixture(t, "with-avoidable.json")) {
		t.Fatal("fixture: no weight")
	}
	for name, doc := range map[string][]byte{"older-reader rev 4": readerFixture(t, "older-reader.json"), "rev 4 Water 0.25": water25} {
		dir := storedRevision4(t)
		failRenameTo(t, hostedRulesName)
		if _, err := StoreHostedRules(dir, doc); err == nil {
			t.Errorf("%s: the store succeeded with the legacy file held", name)
		}
		assertCommittedRevision4(t, name, dir)
		renameFile = os.Rename
	}
}

// Every rename after the legacy file's fails (the store's commit): the store
// fails and never activates the new rules; the committed revision 4 keeps
// scoring with its tag.
func TestHostedRulesFailedCommitKeepsTheCommittedRevision(t *testing.T) {
	for _, next := range []string{"with-avoidable.json", "older-reader.json"} {
		dir := storedRevision4(t)
		old, oldDelay := renameFile, renameRetryDelay
		legacyDone := false
		renameFile = func(from, to string) error {
			if legacyDone {
				return errInjected
			}
			if err := old(from, to); err != nil {
				return err
			}
			legacyDone = filepath.Base(to) == hostedRulesName
			return nil
		}
		renameRetryDelay = time.Millisecond
		if _, err := StoreHostedRules(dir, revision5(t, next)); err == nil {
			t.Errorf("%s: the store succeeded with its commit failing", next)
		}
		renameFile, renameRetryDelay = old, oldDelay
		assertCommittedRevision4(t, next, dir)
	}
}

// The first rename (the extended file) fails: nothing was replaced, so the
// cached revision 4 still scores with its weights, as "kept the cached copy"
// says, and keeps its tag.
func TestHostedRulesFailedFirstRenameKeepsTheCachedRevision(t *testing.T) {
	dir := storedRevision4(t)
	failRenameTo(t, hostedRulesExtendedName)
	_, err := StoreHostedRules(dir, revision5(t, "with-avoidable.json"))
	if err == nil || errors.Is(err, ErrHostedRulesNotKept) || errors.Is(err, ErrHostedRulesRefused) {
		t.Fatalf("store error %v, want a plain failure with the cache kept", err)
	}
	c := loaded(t, dir)
	if w, _ := c.AvoidableAdjustment(3345, 1328846); c.RulesSource().Revision != 4 || w != 0.5 {
		t.Errorf("revision %d weight %v, want the kept revision 4 at 0.5", c.RulesSource().Revision, w)
	}
	if got, want := HostedRulesETag(dir), quotedHash(readerFixture(t, "with-avoidable.json")); got != want {
		t.Errorf("tag %s, want revision 4's %s", got, want)
	}
	assertNoTemps(t, dir)
}

// A store without the section whose final remove of the extended copy fails:
// the extended file already holds the same revision, so revision 5 scores,
// without officer weights, and nothing of revision 4 is read.
func TestHostedRulesFailedRemoveStillScoresTheNewRevision(t *testing.T) {
	dir := storedRevision4(t)
	old := removeFile
	removeFile = func(string) error { return errInjected }
	t.Cleanup(func() { removeFile = old })
	if _, err := StoreHostedRules(dir, revision5(t, "older-reader.json")); err != nil {
		t.Fatalf("store: %v", err)
	}
	c := loaded(t, dir)
	if w, note := c.AvoidableAdjustment(3345, 1328846); c.RulesSource().Revision != 5 || w != 1 || note != "" {
		t.Errorf("revision %d, Boiling Water %v %q; want revision 5 without officer weights", c.RulesSource().Revision, w, note)
	}
}

// A rename that fails while a reader briefly holds the file is retried.
func TestHostedRulesRenameIsRetried(t *testing.T) {
	dir := storedRevision4(t)
	old, oldDelay := renameFile, renameRetryDelay
	fails := 0
	renameFile = func(from, to string) error {
		if filepath.Base(to) == hostedRulesName && fails < 3 {
			fails++
			return errInjected
		}
		return old(from, to)
	}
	renameRetryDelay = time.Millisecond
	t.Cleanup(func() { renameFile, renameRetryDelay = old, oldDelay })
	if _, err := StoreHostedRules(dir, revision5(t, "with-avoidable.json")); err != nil {
		t.Fatalf("store with 3 failed tries: %v", err)
	}
	if c := loaded(t, dir); c.RulesSource().Revision != 5 {
		t.Errorf("revision %d, want 5", c.RulesSource().Revision)
	}
}

// Review round 3 non-blocking 1: an extended copy the loader refuses (an
// unpaired surrogate as a weight), paired with a valid legacy file of the same
// revision, scores with the legacy file, not the built-in rules.
func TestHostedRulesCorruptExtendedCopyFallsBackToLegacy(t *testing.T) {
	dir := storedRevision4(t)
	ext := filepath.Join(dir, hostedRulesExtendedName)
	b, err := os.ReadFile(ext)
	if err != nil {
		t.Fatal(err)
	}
	bad := bytes.Replace(b, []byte(`"weight": 0.5`), []byte(`"weight": "\ud800"`), 1)
	if bytes.Equal(bad, b) {
		t.Fatal("fixture: no weight")
	}
	if err = os.WriteFile(ext, bad, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := checkRules(bad); err == nil {
		t.Fatal("control: the loader accepts the corrupt copy")
	}
	c := loaded(t, dir)
	if w, note := c.AvoidableAdjustment(3345, 1328846); !c.RulesSource().Hosted || c.RulesSource().Revision != 4 || w != 1 || note != "" {
		t.Errorf("%+v, Boiling Water %v %q; want the legacy revision 4 (no section)", c.RulesSource(), w, note)
	}
}

func assertNoTemps(t *testing.T, dir string) {
	t.Helper()
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("temp file left: %s", e.Name())
		}
	}
}

// The extended file has its own read limit: a pair at the limit (the extended
// copy padded to exactly the hosted maximum) is read and scores the officers'
// weights; the tag is the extended copy's.
func TestHostedRulesExtendedCacheAtTheLimitIsRead(t *testing.T) {
	dir := t.TempDir()
	ext := padded(t, readerFixture(t, "with-avoidable.json"), cfg.HostedRulesMaxBytes())
	legacy, has := stripAvoidable(ext)
	if !has {
		t.Fatal("fixture: no section")
	}
	writeFile(t, filepath.Join(dir, hostedRulesExtendedName), ext)
	writeFile(t, filepath.Join(dir, hostedRulesName), legacy)
	if got := HostedRulesETag(dir); got != quotedSHA(ext) {
		t.Errorf("tag %s, want the extended copy's", got)
	}
	c := loaded(t, dir)
	if w, _ := c.AvoidableAdjustment(3345, 1328846); c.RulesSource().Revision != 4 || w != 0.5 {
		t.Errorf("revision %d weight %v, want 4 and 0.5", c.RulesSource().Revision, w)
	}
}

// The loader reads the rules cache at the path it is given (as before the
// pair): the legacy file there, paired with the extended file beside it.
func TestHostedRulesLoaderReadsTheGivenPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "elsewhere.json")
	writeFile(t, path, rulesGolden(t))
	c, err := cachedWithRules(embedded, nil, rulesAt(path))()
	if err != nil || !c.RulesSource().Hosted || c.RulesSource().Revision != 3 {
		t.Fatalf("%+v, %v; want the cache at the given path (revision 3)", c.RulesSource(), err)
	}
}
