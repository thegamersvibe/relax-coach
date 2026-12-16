package raidrules

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// storedDocuments lists dir's raid-prep-rules-sha256-*.json files.
func storedDocuments(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		if strings.HasPrefix(e.Name(), hostedRulesDocPrefix) {
			out = append(out, e.Name())
		}
	}
	return out
}

// revisionN is with-avoidable.json at revision n (Boiling Water at weight 1).
func revisionN(t *testing.T, n int) []byte {
	t.Helper()
	return bytes.Replace(revision5(t, "with-avoidable.json"), []byte(`"revision": 5,`), []byte(`"revision": `+strconv.Itoa(n)+`,`), 1)
}

// Review r5 non-blocking 1: failed saves do not pile up documents. After any
// number of failed saves the folder holds the committed document and at most
// the one the last save wrote, and the committed revision keeps scoring.
// Three saves are enough: without the cleanup they leave four documents. (Each
// save is two full rules loads, slow under -race.)
func TestHostedRulesFailedSavesLeaveOneUncommittedDocument(t *testing.T) {
	dir := storedRevision4(t)
	failRenameTo(t, hostedRulesName)
	for n := 5; n < 8; n++ {
		if _, err := StoreHostedRules(dir, revisionN(t, n)); err == nil {
			t.Fatalf("revision %d: store succeeded with the legacy file held", n)
		}
	}
	assertCommittedRevision4(t, "after 3 failed saves", dir)
	if docs := storedDocuments(t, dir); len(docs) > 2 {
		t.Errorf("%d documents after 3 failed saves, want at most 2: %v", len(docs), docs)
	}
}

// Review r5 non-blocking 2: the cleanup after a save only removes names whose
// middle part is a sha256 (64 lowercase hex digits).
func TestHostedRulesCleanupKeepsOtherNames(t *testing.T) {
	dir := storedRevision4(t)
	other := filepath.Join(dir, hostedRulesDocPrefix+"backup.json")
	writeFile(t, other, []byte("{}"))
	if _, err := StoreHostedRules(dir, revisionN(t, 5)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("%s removed: %v", filepath.Base(other), err)
	}
	if docs := storedDocuments(t, dir); len(docs) != 2 {
		t.Errorf("documents %v, want the new one and the backup", docs)
	}
}

// Review r5 non-blocking 3: a damaged stored document falls back to the
// legacy file untagged, and stays untagged after a save that fails, until a
// save succeeds.
func TestHostedRulesDamagedDocumentStaysUntaggedAfterAFailedSave(t *testing.T) {
	dir := storedRevision4(t)
	ext := docPath(dir, sha256Hex(readerFixture(t, "with-avoidable.json")))
	b, err := os.ReadFile(ext)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, ext, bytes.Replace(b, []byte(`"weight": 0.5`), []byte(`"weight": "\ud800"`), 1))
	untagged := func(label string) {
		t.Helper()
		c := loaded(t, dir)
		if !c.RulesSource().Hosted || c.RulesSource().Revision != 4 {
			t.Errorf("%s: %+v, want the legacy revision 4", label, c.RulesSource())
		}
		if tag := HostedRulesETag(dir); tag != "" {
			t.Errorf("%s: tag %s, want none", label, tag)
		}
	}
	untagged("before the save")
	failRenameTo(t, hostedRulesName)
	if _, err := StoreHostedRules(dir, revisionN(t, 5)); err == nil {
		t.Fatal("store succeeded with the legacy file held")
	}
	untagged("after a failed save")
}
