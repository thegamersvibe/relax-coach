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

// The legacy rename (last) fails after the extended file was replaced: the
// cache is not used (the built-in rules score, no officer weight under
// revision 4's label) and no tag is sent, so the next start downloads again;
// that download restores the officers' rules.
func TestHostedRulesFailedLegacyRenameDropsTheWholeCache(t *testing.T) {
	for _, next := range []string{"with-avoidable.json", "older-reader.json"} {
		dir := storedRevision4(t)
		failRenameTo(t, hostedRulesName)
		_, err := StoreHostedRules(dir, revision5(t, next))
		if !errors.Is(err, ErrHostedRulesNotKept) {
			t.Errorf("%s: store error %v, want ErrHostedRulesNotKept (the cached copy was not kept)", next, err)
		}
		c := loaded(t, dir)
		w, note := c.AvoidableAdjustment(3345, 1328846)
		if c.RulesSource().Hosted || w != 1 || note != "" {
			t.Errorf("%s: after a failed legacy rename: %+v, Boiling Water %v %q; want the built-in rules, not revision 4 without its weights", next, c.RulesSource(), w, note)
		}
		if tag := HostedRulesETag(dir); tag != "" {
			t.Errorf("%s: tag %s after a failed store, want none (the next start downloads again)", next, tag)
		}
		renameFile = os.Rename
		if _, err := StoreHostedRules(dir, revision5(t, next)); err != nil {
			t.Fatalf("%s: the next download: %v", next, err)
		}
		c = loaded(t, dir)
		if w, _ := c.AvoidableAdjustment(3345, 1328846); c.RulesSource().Revision != 5 || w != 1 {
			t.Errorf("%s: after the next download: revision %d weight %v, want 5 and 1", next, c.RulesSource().Revision, w)
		}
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
