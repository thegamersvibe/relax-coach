package raidrules

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// Review rounds 3 and 4 blocker 2: the cache is what the manifest commits. A
// store that fails at any step, or a failed remove, never leaves a revision
// label scoring without its officers' weights, and never drops the committed
// rules.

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

// storedRevision4 is a new dir holding revision 4 with the section (Boiling
// Water at weight 0.5), checked as the control. The store and its control run
// once per test binary (each is a full rules load, slow under -race); every
// caller gets its own folder with a byte-for-byte copy of the files that store
// left, so no test sees another's changes.
func storedRevision4(t *testing.T) string {
	t.Helper()
	files, err := revision4Files()
	if err != nil {
		t.Fatal(err)
	}
	return copiedFolder(t, files)
}

// copiedFolder is a new dir holding files.
func copiedFolder(t *testing.T, files []storedFile) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.name), f.data, f.perm); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// folderFiles is dir's files (regular files only).
func folderFiles(dir string) ([]storedFile, error) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []storedFile
	for _, e := range es {
		st, err := os.Lstat(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", e.Name())
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		files = append(files, storedFile{e.Name(), b, st.Mode().Perm()})
	}
	if len(files) == 0 {
		return nil, errors.New("no files")
	}
	return files, nil
}

type storedFile struct {
	name string
	data []byte
	perm os.FileMode
}

// revision4Files stores revision 4 once in a folder of its own, checks it as
// the control, and keeps that folder's files (regular files only). It runs
// with the real file seams, whatever the calling test has swapped in.
var revision4Files = sync.OnceValues(func() ([]storedFile, error) {
	rename, remove, write := renameFile, removeFile, writeSnapshot
	renameFile, removeFile = os.Rename, os.Remove
	writeSnapshot = func(f *os.File, raw []byte) error { _, err := f.Write(raw); return err }
	defer func() { renameFile, removeFile, writeSnapshot = rename, remove, write }()
	parent, err := os.MkdirTemp("", "raidrules-rev4-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(parent)
	dir := filepath.Join(parent, "raid-rules")
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join("..", "internal", "raid", "cfg", "testdata", "hosted-rules", "raid-rules-reader", "with-avoidable.json"))
	if err != nil {
		return nil, err
	}
	if _, err := StoreHostedRules(dir, raw); err != nil {
		return nil, err
	}
	c, err := cachedWithRules(embedded, nil, rulesAt(filepath.Join(dir, hostedRulesName)))()
	if err != nil {
		return nil, err
	}
	if w, _ := c.AvoidableAdjustment(3345, 1328846); c.RulesSource().Revision != 4 || w != 0.5 {
		return nil, fmt.Errorf("control: revision %d weight %v, want 4 and 0.5", c.RulesSource().Revision, w)
	}
	files, err := folderFiles(dir)
	if err != nil {
		return nil, fmt.Errorf("control: the stored folder: %w", err)
	}
	return files, nil
})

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

// The rename that keeps the new document fails: nothing the manifest names
// was replaced, so the committed revision 4 still scores with its weights and
// its tag, as "kept the cached copy" says, and no temp file is left.
func TestHostedRulesFailedDocumentRenameKeepsTheCachedRevision(t *testing.T) {
	dir := storedRevision4(t)
	old, oldDelay := renameFile, renameRetryDelay
	renameFile = func(from, to string) error {
		if strings.HasPrefix(filepath.Base(to), hostedRulesDocPrefix) {
			return errInjected
		}
		return old(from, to)
	}
	renameRetryDelay = time.Millisecond
	t.Cleanup(func() { renameFile, renameRetryDelay = old, oldDelay })
	_, err := StoreHostedRules(dir, revision5(t, "with-avoidable.json"))
	if err == nil || errors.Is(err, ErrHostedRulesRefused) {
		t.Fatalf("store error %v, want a plain failure with the cache kept", err)
	}
	assertCommittedRevision4(t, "document rename", dir)
	assertNoTemps(t, dir)
}

// A store without the section whose removal of the earlier stored document
// fails: the commit already names the new document, so revision 5 scores,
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

// Review round 3 non-blocking 1: a stored document that is damaged (an
// unpaired surrogate as a weight, so it no longer has its committed sha256),
// with the committed legacy file of the same revision, scores with the legacy
// file, not the built-in rules, and gets no tag (the next start downloads).
func TestHostedRulesCorruptExtendedCopyFallsBackToLegacy(t *testing.T) {
	dir := storedRevision4(t)
	ext := docPath(dir, sha256Hex(readerFixture(t, "with-avoidable.json")))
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
	if tag := HostedRulesETag(dir); tag != "" {
		t.Errorf("tag %s, want none for a damaged document", tag)
	}
}

// Review round 4 blocker 2: the manifest is the commit. A manifest that names
// a document that is not there, or that is not a valid manifest, is no cache
// at all: the built-in rules score, no tag, the next start downloads again.
func TestHostedRulesUnverifiablePairIsNoCache(t *testing.T) {
	for name, damage := range map[string]func(t *testing.T, dir string){
		"document missing": func(t *testing.T, dir string) {
			if err := os.Remove(docPath(dir, sha256Hex(readerFixture(t, "with-avoidable.json")))); err != nil {
				t.Fatal(err)
			}
			// and the legacy file is not the committed one either
			writeFile(t, filepath.Join(dir, hostedRulesName), rulesGolden(t))
		},
		"manifest not valid": func(t *testing.T, dir string) {
			writeFile(t, filepath.Join(dir, hostedRulesCommitName), []byte(`{"schema":1,"document":"x"}`))
		},
		// Review r5 blocker 2: the manifest is one JSON object and nothing after it,
		// with each member once.
		"manifest with a trailing }": func(t *testing.T, dir string) {
			editCommit(t, dir, func(b []byte) []byte { return append(b, '}') })
		},
		"manifest with trailing bytes": func(t *testing.T, dir string) {
			editCommit(t, dir, func(b []byte) []byte { return append(b, " x"...) })
		},
		"manifest with a second object": func(t *testing.T, dir string) {
			editCommit(t, dir, func(b []byte) []byte { return append(b, b...) })
		},
		"manifest with a duplicate document member": func(t *testing.T, dir string) {
			editCommit(t, dir, func(b []byte) []byte {
				return bytes.Replace(b, []byte(`{`), []byte(`{"document":"not a hash",`), 1)
			})
		},
	} {
		dir := storedRevision4(t)
		damage(t, dir)
		if c := loaded(t, dir); c.RulesSource().Hosted {
			t.Errorf("%s: %+v, want the built-in rules", name, c.RulesSource())
		}
		if tag := HostedRulesETag(dir); tag != "" {
			t.Errorf("%s: tag %s, want none", name, tag)
		}
		if HostedRulesInUse(dir) {
			t.Errorf("%s: reported in use", name)
		}
	}
}

// editCommit rewrites dir's commit manifest with edit applied to its bytes.
func editCommit(t *testing.T, dir string, edit func([]byte) []byte) {
	t.Helper()
	path := filepath.Join(dir, hostedRulesCommitName)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, edit(bytes.TrimSpace(b)))
}

// A valid manifest written another way (members reordered, spaced, a final
// newline) still commits the pair: the cache scores with its tag.
func TestHostedRulesManifestLayoutIsFree(t *testing.T) {
	dir := storedRevision4(t)
	m, _, ok := readCommit(dir)
	if !ok {
		t.Fatal("control: manifest not read")
	}
	writeFile(t, filepath.Join(dir, hostedRulesCommitName),
		[]byte("{ \"legacy\": \""+m.Legacy+"\",\n  \"document\": \""+m.Document+"\", \"schema\": 1 }\n"))
	assertCommittedRevision4(t, "reordered manifest", dir)
	if !HostedRulesInUse(dir) {
		t.Error("reordered manifest: not in use")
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

// The stored document has its own read limit: a document padded to exactly
// the hosted maximum is stored, read and scores the officers' weights; the
// tag is the document's.
func TestHostedRulesExtendedCacheAtTheLimitIsRead(t *testing.T) {
	dir := t.TempDir()
	ext := padded(t, readerFixture(t, "with-avoidable.json"), cfg.HostedRulesMaxBytes())
	if _, err := StoreHostedRules(dir, ext); err != nil {
		t.Fatal(err)
	}
	if got := HostedRulesETag(dir); got != quotedSHA(ext) {
		t.Errorf("tag %s, want the document's", got)
	}
	c := loaded(t, dir)
	if w, _ := c.AvoidableAdjustment(3345, 1328846); c.RulesSource().Revision != 4 || w != 0.5 {
		t.Errorf("revision %d weight %v, want 4 and 0.5", c.RulesSource().Revision, w)
	}
}

// The loader reads the rules cache at the path it is given (as before the
// manifest): the legacy file there, with the manifest beside it.
func TestHostedRulesLoaderReadsTheGivenPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "elsewhere.json")
	writeFile(t, path, rulesGolden(t))
	c, err := cachedWithRules(embedded, nil, rulesAt(path))()
	if err != nil || !c.RulesSource().Hosted || c.RulesSource().Revision != 3 {
		t.Fatalf("%+v, %v; want the cache at the given path (revision 3)", c.RulesSource(), err)
	}
}
