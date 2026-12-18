package main

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

// CI's explicit release-contract step supplies the actual built assets and the
// fixture produced by the published 1.9.0 implementation, not a copied writer.
func TestRestorePublished190Fixture(t *testing.T) {
	source := os.Getenv("RC_PUBLISHED_GAME")
	if source == "" {
		t.Skip("run test/test_restore_release.py for the frozen producer proof")
	}
	accountConfigEnv(t)
	game := filepath.Join(t.TempDir(), "_forever_")
	if e := os.CopyFS(game, os.DirFS(source)); e != nil {
		t.Fatal(e)
	}
	v, b := restoreStart(t, game, restoreClosed)
	restoreNotice(t, v, "5 restored")
	for _, name := range []string{"ForeverCoach", "RelaxRaid", "RelaxQuestPlanner", "Journey"} {
		restoreBytes(t, game, "Interface/AddOns/"+name+"/Core.lua", name)
	}
	restoreBytes(t, game, "WTF/Account/A#1/SavedVariables/RelaxRaid.lua", officerSave())
	restoreBytes(t, game, "WTF/Account/A#1/SavedVariables/RelaxRaidDB.lua", "stray variable-named file")
	restoreBytes(t, game, "Interface/AddOns/AHProfit/keep.lua", "profit")
	restoreBytes(t, game, "Interface/AddOns/Foreign/keep.lua", "neighbour")
	if !v.HasRaids {
		t.Fatal("real saved officer rank failed admission")
	}
	if _, e := b.Call("raidPage", nil); e != nil {
		t.Fatal(e)
	}
}
func TestRestoreReleaseBundleAllowlist(t *testing.T) {
	dir := os.Getenv("RC_ASSETS")
	if dir == "" {
		t.Skip("run test/test_restore_release.py against the real archive")
	}
	payload, e := os.ReadFile(filepath.Join(dir, "RelaxCoach-RaidBundle-1.9.14.zip"))
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if e != nil {
		t.Fatal(e)
	}
	roots := addonGuildRootsFor("1.9.14")
	found := map[string]bool{}
	for _, f := range z.File {
		if !addonGuildPath(f.Name, f.FileInfo().IsDir(), addonPublicFilesForVersion("1.9.14"), roots) {
			t.Fatalf("real bundle outside allowlist: %s", f.Name)
		}
		if root := addonGuildRoot(f.Name, roots); root != "" {
			found[root] = true
		}
	}
	for _, root := range roots {
		if !found[root] {
			t.Fatalf("bundle missing root: %s", root)
		}
	}
	if !found[addonRaidRoot] {
		t.Fatal("RelaxRaid omitted")
	}
	game := guildGame(t)
	result, e := guildUpdaterForVersion(t, payload, "1.9.14").apply(context.Background(), game, guildInfoForVersion("1.9.14"))
	if e != nil || result.Version != "1.9.14" {
		t.Fatalf("actual 1.9.14 bundle refused: %+v %v", result, e)
	}
	t.Logf("all %d runtime roots admitted, including RelaxRaid; actual installer wrote %d runtime files", len(found), result.UpdatedFiles)
}
