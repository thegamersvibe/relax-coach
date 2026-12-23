package main

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// Run by test/test_restore_release.py with the real archive and a quarantine
// produced by the frozen published 1.9.0 mover. No user/game files are used.
func TestRestorePublished190ThenApply1919(t *testing.T) {
	source, assets := os.Getenv("RC_PUBLISHED_GAME"), os.Getenv("RC_ASSETS")
	if source == "" || assets == "" {
		t.Skip("run test/test_restore_release.py for the published restore + actual bundle apply")
	}
	accountConfigEnv(t)
	game := filepath.Join(t.TempDir(), "_forever_")
	if err := os.CopyFS(game, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	payload, err := os.ReadFile(filepath.Join(assets, "RelaxCoach-RaidBundle-1.9.19.zip"))
	if err != nil {
		t.Fatal(err)
	}
	// Actual WoW filenames stayed in place in 1.9.0; the recorded stray is
	// restored under its exact old name. Keep both save scopes and backups.
	for _, scope := range []string{"WTF/Account/A#1/SavedVariables/", "WTF/Account/A#1/Realm/Alpha/SavedVariables/"} {
		for _, name := range []string{"ForeverCoach.lua", "Journey.lua", "RelaxQuestPlanner.lua", "RelaxRaid.lua.bak"} {
			addonPut(t, game, scope+name, "synthetic settings: "+scope+name)
		}
	}
	savesBefore := addonTreeHashes(t, filepath.Join(game, "WTF"))
	u := guildUpdaterForVersion(t, payload, "1.9.19")
	a := &App{raidNow: raidTestClock}
	a.setGame(game)
	applies := 0
	b := newNativeBridge(a, false, nativeServices{
		ready: func(context.Context) error { return nil }, gameOpen: restoreClosed,
		check: func(_ context.Context, current string) (AddonReleaseInfo, error) {
			if current != "1.8.2" {
				t.Fatalf("check did not see the restored version: %q", current)
			}
			return guildInfoForVersion("1.9.19"), nil
		},
		apply: func(ctx context.Context, path string, info AddonReleaseInfo) (AddonUpdateResult, error) {
			applies++
			return u.apply(ctx, path, info)
		},
	})
	defer b.Close()
	before, err := b.Call("reportRefresh", nil)
	if err != nil || before.(nativeReport).InstalledVersion != "0.0.0" {
		t.Fatalf("fixture was not retired: %+v %v", before, err)
	}
	if _, err = b.Call("appReady", nil); err != nil {
		t.Fatal(err)
	}
	after, err := b.Call("reportRefresh", nil)
	if err != nil || after.(nativeReport).InstalledVersion != "1.8.2" {
		t.Fatalf("restore did not recover the installed version: %+v %v", after, err)
	}
	restoreNotice(t, after.(nativeReport), "5 restored")
	for name, hash := range savesBefore {
		if addonTreeHashes(t, filepath.Join(game, "WTF"))[name] != hash {
			t.Fatalf("restore changed real saved settings: %s", name)
		}
	}
	saves := addonTreeHashes(t, filepath.Join(game, "WTF"))
	retired := addonTreeHashes(t, filepath.Join(game, "RelaxCoachRetired"))
	originals := map[string]map[string]string{}
	for _, name := range []string{"ForeverCoach", "Journey", "RelaxQuestPlanner", "RelaxRaid"} {
		originals[name] = addonTreeHashes(t, filepath.Join(game, "Interface", "AddOns", name))
		restoreBytes(t, game, "Interface/AddOns/"+name+"/unbundled/keep.txt", "restored extra: "+name)
	}
	if _, err = b.Call("checkAddon", nil); err != nil {
		t.Fatal(err)
	}
	value, err := b.Call("applyAddon", nativeArgs("1.9.19"))
	if err != nil {
		t.Fatal(err)
	}
	result := value.(AddonUpdateResult)
	if applies != 1 || result.Version != "1.9.19" || InstalledCoachVersion(game) != "1.9.19" || result.BackupPath == "" {
		t.Fatalf("real apply failed: count=%d result=%+v", applies, result)
	}
	// The normal installer swaps whole folders at their canonical paths, not
	// a file-by-file merge. Every restored byte, including unbundled files,
	// remains in the normal previous/ backup rather than being deleted.
	for name, want := range originals {
		backup := filepath.Join(result.BackupPath, "Interface", "AddOns", name)
		if !reflect.DeepEqual(addonTreeHashes(t, backup), want) {
			t.Fatalf("restored files lost from backup: %s", name)
		}
	}
	if !reflect.DeepEqual(saves, addonTreeHashes(t, filepath.Join(game, "WTF"))) || !reflect.DeepEqual(retired, addonTreeHashes(t, filepath.Join(game, "RelaxCoachRetired"))) {
		t.Fatal("apply changed saved settings or retained restore journals")
	}
	entries, err := os.ReadDir(filepath.Join(game, "Interface", "AddOns"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	if !reflect.DeepEqual(names, []string{"AHProfit", "Foreign", "ForeverCoach", "Journey", "RelaxQuestPlanner", "RelaxRaid"}) {
		t.Fatalf("duplicate or unexpected active addon folders: %v", names)
	}
	z, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		t.Fatal(err)
	}
	files := 0
	for _, f := range z.File {
		if f.FileInfo().IsDir() || !guildRuntime(f.Name) {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		want, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		restoreBytes(t, game, f.Name, string(want))
		files++
	}
	if result.UpdatedFiles != files {
		t.Fatalf("runtime inventory: applied=%d verified=%d", result.UpdatedFiles, files)
	}
	for _, path := range []string{"Interface/AddOns/AHProfit/keep.lua", "Interface/AddOns/Foreign/keep.lua"} {
		want := "neighbour"
		if strings.Contains(path, "AHProfit") {
			want = "profit"
		}
		restoreBytes(t, game, path, want)
	}
	t.Logf("restored 1.8.2 -> real apply 1.9.19 once: %d active bundle files verified; four original trees including unbundled files retained in backup; no duplicate active folders; saved settings/journals unchanged", files)
}
