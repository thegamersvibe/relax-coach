package raidrules

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// skipWithoutReadOnlyFolders skips a test that needs a folder this user
// cannot write to: Windows ignores the mode bits and root ignores them.
func skipWithoutReadOnlyFolders(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user cannot write to")
	}
}

// readOnly sets mode 0500 on the folders and restores 0700 when the test ends.
func readOnly(t *testing.T, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		dir := dir
		t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
		if err := os.Chmod(dir, 0500); err != nil {
			t.Fatal(err)
		}
	}
}

func writable(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
}

// scoredSource is the rules source of the config the app would load from the
// cache in dir.
func scoredSource(t *testing.T, dir string) cfg.RulesSource {
	t.Helper()
	c, err := cachedWithRules(embedded, nil, rulesAt(filepath.Join(dir, hostedRulesName)))()
	if err != nil {
		t.Fatal(err)
	}
	return c.RulesSource()
}

// cachedRules is a cache folder inside its own app data folder, holding the
// golden document (revision 3).
func cachedRules(t *testing.T) (appData, dir string, golden []byte) {
	t.Helper()
	appData = t.TempDir()
	dir = filepath.Join(appData, "raid-rules")
	golden = rulesGolden(t)
	if _, err := StoreHostedRules(dir, golden); err != nil {
		t.Fatal(err)
	}
	return appData, dir, golden
}

// A withdrawal neither removed nor recorded on disk still holds for the rest
// of this process: when the app data folder takes files again later in the
// same run, the withdrawn cache gets no tag and does not score.
func TestHostedRulesWithdrawalHoldsInProcessWithoutADiskRecord(t *testing.T) {
	skipWithoutReadOnlyFolders(t)
	appData, dir, golden := cachedRules(t)
	readOnly(t, dir, appData)
	if err := ClearHostedRules(dir); err == nil {
		t.Fatal("the cache was removed: the locked delete was not exercised")
	}
	writable(t, appData)
	if entries, _ := os.ReadDir(appData); len(entries) != 1 {
		t.Fatalf("%d entries in the app data folder, want only the cache folder: a record was saved", len(entries))
	}
	if b, _ := os.ReadFile(filepath.Join(dir, hostedRulesName)); !bytes.Equal(b, golden) {
		t.Fatal("the withdrawn cache changed")
	}
	if tag := HostedRulesETag(dir); tag != "" {
		t.Errorf("a cache withdrawn in this process sends the tag %s", tag)
	}
	if src := scoredSource(t, dir); src.Hosted {
		t.Errorf("a cache withdrawn in this process scores: %+v", src)
	}
}

// A new document that cannot be stored does not lift a withdrawal: the old,
// withdrawn cache still gets no tag and does not score.
func TestHostedRulesFailedStoreKeepsTheWithdrawal(t *testing.T) {
	skipWithoutReadOnlyFolders(t)
	_, dir, golden := cachedRules(t)
	readOnly(t, dir)
	if err := ClearHostedRules(dir); err == nil {
		t.Fatal("the cache was removed: the locked delete was not exercised")
	}
	next := bytes.Replace(golden, []byte(`"revision": 3`), []byte(`"revision": 4`), 1)
	if bytes.Equal(next, golden) {
		t.Fatal("edit did not apply")
	}
	if _, err := StoreHostedRules(dir, next); err == nil {
		t.Fatal("stored into a read-only cache folder")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, hostedRulesName)); !bytes.Equal(b, golden) {
		t.Fatal("the cache changed")
	}
	if tag := HostedRulesETag(dir); tag != "" {
		t.Errorf("after a failed store the withdrawn cache sends the tag %s", tag)
	}
	if src := scoredSource(t, dir); src.Hosted {
		t.Errorf("after a failed store the withdrawn cache scores: %+v", src)
	}
}

// A store that cannot lift the saved withdrawal reports failure: a later
// start would still find the cache withdrawn, so the new document does not
// score, and the app must not say it was kept.
func TestHostedRulesStoreReportsAWithdrawalItCannotLift(t *testing.T) {
	appData := t.TempDir()
	dir := filepath.Join(appData, "raid-rules")
	// Something that cannot be removed sits where the withdrawal is saved.
	if err := os.MkdirAll(filepath.Join(withdrawnMark(dir), "kept"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := StoreHostedRules(dir, rulesGolden(t)); err == nil {
		t.Error("the store reports success while the withdrawal stays saved")
	}
	if src := scoredSource(t, dir); src.Hosted {
		t.Errorf("the rules score while the withdrawal stays saved: %+v", src)
	}
}

// Clearing leaves anything at the cache's place that is not a regular file
// (a folder; a link, not where it points) and reports that the cache could
// not be removed.
func TestHostedRulesClearLeavesWhatIsNotARegularFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "raid-rules")
	folder := filepath.Join(dir, hostedRulesName)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := ClearHostedRules(dir); err == nil {
		t.Error("clearing a folder at the cache's place reports success")
	}
	if st, err := os.Lstat(folder); err != nil || !st.IsDir() {
		t.Errorf("the folder at the cache's place was removed: %v", err)
	}
	if runtime.GOOS == "windows" {
		return // creating links needs privileges on Windows
	}
	dir = filepath.Join(t.TempDir(), "raid-rules")
	outside := filepath.Join(t.TempDir(), "elsewhere.json")
	writeFile(t, outside, rulesGolden(t))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, hostedRulesName)
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := ClearHostedRules(dir); err == nil {
		t.Error("clearing a link at the cache's place reports success")
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link at the cache's place was removed: %v", err)
	}
	if b, _ := os.ReadFile(outside); !bytes.Equal(b, rulesGolden(t)) {
		t.Error("the file the link points to changed")
	}
}

// Trust follows the app data folder, where a withdrawal would be saved, not
// the cache folder: a cache in a read-only cache folder whose app data folder
// takes files keeps its tag and scores.
func TestHostedRulesReadOnlyCacheFolderIsTrustedWhenAWithdrawalCanBeSaved(t *testing.T) {
	skipWithoutReadOnlyFolders(t)
	_, dir, golden := cachedRules(t)
	readOnly(t, dir)
	if tag := HostedRulesETag(dir); tag != quotedSHA(golden) {
		t.Errorf("tag %q, want %q", tag, quotedSHA(golden))
	}
	if src := scoredSource(t, dir); src != (cfg.RulesSource{Hosted: true, Revision: 3, Saved: "2026-12-08"}) {
		t.Errorf("the cache does not score: %+v", src)
	}
}
