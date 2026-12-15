package main

// Added only to archived published app sources by test_restore_release.py.
// The candidate is the actual release EXE and checksum file, never a mock PE.
import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPublishedAppUpdatesToActual1910(t *testing.T) {
	if want := os.Getenv("RC_OLD_VERSION"); want == "" || Version != want {
		t.Fatalf("wrong published app: %q", Version)
	}
	dir := os.Getenv("RC_ASSETS")
	exe, err := os.ReadFile(filepath.Join(dir, "RelaxCoach.exe"))
	if err != nil {
		t.Fatal(err)
	}
	sums, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS.txt"))
	if err != nil {
		t.Fatal(err)
	}
	requests := map[string]int{}
	release := appTestRelease("v1.9.10")
	release["assets"] = append(release["assets"].([]map[string]any), map[string]any{"name": "RelaxCoach-RaidBundle-1.9.10.zip", "browser_download_url": addonReleasePrefix + "download/v1.9.10/RelaxCoach-RaidBundle-1.9.10.zip"})
	u := appTestUpdater(t, func(w http.ResponseWriter, r *http.Request) {
		requests[r.URL.Path]++
		switch {
		case strings.HasSuffix(r.URL.Path, "/latest"):
			json.NewEncoder(w).Encode(release)
		case strings.HasSuffix(r.URL.Path, "/SHA256SUMS.txt"):
			w.Write(sums)
		case strings.HasSuffix(r.URL.Path, "/RelaxCoach.exe"):
			w.Write(exe)
		default:
			t.Errorf("app updater requested non-app asset: %s", r.URL.Path)
			http.Error(w, "unexpected asset", 404)
		}
	})
	ctx := context.Background()
	offer, err := u.check(ctx, Version)
	if err != nil || !offer.Available || offer.Version != "1.9.10" {
		t.Fatalf("offer=%+v err=%v", offer, err)
	}
	root := t.TempDir()
	target := filepath.Join(root, "RelaxCoach.exe")
	old := appTestPE() // synthetic installed parent only, not the candidate
	old[513] = 1
	if err = os.WriteFile(target, old, 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"Interface/AddOns/RelaxRaid/Core.lua", "WTF/Account/A#1/SavedVariables/RelaxRaid.lua", "neighbour.txt"} {
		addonPut(t, root, path, "untouched")
	}
	runtime := appRuntimeState{Target: target, SHA: appDigest(old), Version: Version, PID: os.Getpid(), Started: "synthetic-parent", Args: []string{"-game", root, "-no-update"}}
	handoffs, moves := 0, 0
	result, err := u.apply(ctx, offer, runtime, func(ctx context.Context, tx appTransaction) error {
		handoffs++
		if tx.OldVersion != Version || tx.Version != "1.9.10" || !reflect.DeepEqual(tx.Args, runtime.Args) {
			t.Fatalf("wrong transaction: %+v", tx)
		}
		assertAppBytes(t, tx.path("candidate.exe"), exe)
		return runAppTransaction(ctx, tx, appWorkerOps{
			waitParent: func(context.Context) error { return nil },
			move: func(from, to string) error {
				moves++
				if !(from == target && to == tx.path("backup.exe") || from == tx.path("candidate.exe") && to == target) {
					t.Fatalf("non-app swap: %s -> %s", from, to)
				}
				return appMoveNew(from, to)
			},
			start: func(path string, args []string, id string) (appChild, error) {
				if path != target || id != tx.ID || !reflect.DeepEqual(args, tx.Args) {
					t.Fatal("wrong launch binding")
				}
				assertAppBytes(t, path, exe)
				return &appFakeChild{}, nil // offline health receipt, not Windows execution
			},
		})
	})
	if err != nil || !result.RestartReady || handoffs != 1 || moves != 2 {
		t.Fatalf("apply=%+v err=%v handoffs=%d moves=%d", result, err, handoffs, moves)
	}
	assertAppBytes(t, target, exe)
	for _, path := range []string{"Interface/AddOns/RelaxRaid/Core.lua", "WTF/Account/A#1/SavedVariables/RelaxRaid.lua", "neighbour.txt"} {
		assertAppBytes(t, filepath.Join(root, path), []byte("untouched"))
	}
	t.Logf("published app %s verified and swapped actual 1.9.10 EXE SHA256=%s; requests=%v; restart args preserved; game files unchanged", Version, appDigest(exe), requests)
}
