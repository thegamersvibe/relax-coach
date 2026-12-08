package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

// isolatedConfigDir is the user config folder every test in this binary sees: a
// fresh temp folder, so no test can read this PC's real app data (for example
// a hosted raid baseline cache in ForeverCoach/raid-baseline).
var isolatedConfigDir string

func TestMain(m *testing.M) {
	// Read before any test can register or reset a lane (raid_pack_extras_test.go).
	raidExtrasAtStart = raidBrowseExtras.Kinds()
	os.Exit(runIsolatedConfig(m))
}

// runIsolatedConfig points os.UserConfigDir at a fresh temp folder for the whole
// test binary, runs the tests, then removes the folder.
func runIsolatedConfig(m *testing.M) int {
	root, err := os.MkdirTemp("", "coach-test-config-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "config isolation:", err)
		return 1
	}
	defer os.RemoveAll(root)
	if err = isolateUserConfig(root); err != nil {
		fmt.Fprintln(os.Stderr, "config isolation:", err)
		return 1
	}
	isolatedConfigDir, err = os.UserConfigDir()
	if err != nil || !insideDir(root, isolatedConfigDir) {
		fmt.Fprintf(os.Stderr, "config isolation: user config dir %q (%v) is not under %q\n", isolatedConfigDir, err, root)
		return 1
	}
	return m.Run()
}

// isolateUserConfig sets the inputs of os.UserConfigDir: APPDATA on Windows,
// HOME on Apple systems and Plan 9, XDG_CONFIG_HOME elsewhere. HOME is left
// alone where it is not one of them.
func isolateUserConfig(root string) error {
	vars := map[string]string{"XDG_CONFIG_HOME": root, "APPDATA": root}
	switch runtime.GOOS {
	case "darwin", "ios", "plan9":
		vars["HOME"] = root
	}
	for name, value := range vars {
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	return nil
}

func insideDir(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func TestUserConfigDirIsIsolatedForTheWholeBinary(t *testing.T) {
	got, err := os.UserConfigDir()
	if err != nil || isolatedConfigDir == "" || got != isolatedConfigDir {
		t.Fatalf("user config dir %q (%v); want the isolated %q", got, err, isolatedConfigDir)
	}
	hosted, err := raidrules.HostedDir()
	if err != nil || !insideDir(isolatedConfigDir, hosted) {
		t.Fatalf("hosted baseline dir %q (%v) is outside the isolated config dir", hosted, err)
	}
}

// plantedChildEnv marks the re-run of this test binary that must not see the
// planted cache. It is read by this test only.
const plantedChildEnv = "COACH_TEST_PLANTED_CONFIG_CHILD"

// plantFakeHome points every os.UserConfigDir input at fake for this test and
// returns the hosted baseline folder an un-isolated lookup would use.
func plantFakeHome(t *testing.T, fake string) string {
	t.Helper()
	t.Setenv("HOME", fake)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(fake, ".config"))
	t.Setenv("APPDATA", filepath.Join(fake, "AppData", "Roaming"))
	t.Setenv("RELAX_RAID_BASELINE_PATH", "")
	dir, err := raidrules.HostedDir()
	if err != nil || !insideDir(fake, dir) {
		t.Fatalf("hosted dir %q (%v) is not under the fake home", dir, err)
	}
	return dir
}

// A valid hosted cache, newer than the shipped fixture, planted where the real
// lookup would find it on a developer PC, is never loaded by this test binary:
// the binary is re-run with that home, and its rules must not come from it.
func TestPlantedHostedCacheIsNeverReadByTests(t *testing.T) {
	const planted = "2026-12-08.1"
	if os.Getenv(plantedChildEnv) == "1" {
		c, err := raidConfig()
		if err != nil {
			t.Fatal(err)
		}
		if c.Forever != nil && c.Forever.Version == planted {
			t.Fatalf("the rules came from the planted hosted cache %s", planted)
		}
		fmt.Println("planted-child: rules checked")
		return
	}
	fake := t.TempDir()
	dir := plantFakeHome(t, fake)
	raw, err := os.ReadFile(filepath.Join("raidrules", "testdata", "forever-snapshot-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.ReplaceAll(raw, []byte(`"2026-12-01.1"`), []byte(`"`+planted+`"`))
	raw = bytes.ReplaceAll(raw, []byte(`"2026-12-01"`), []byte(`"2026-12-08"`))
	if version, err := raidrules.StoreHosted(dir, raw); err != nil || version != planted {
		t.Fatalf("plant: %q %v", version, err)
	}
	if raidrules.HostedETag(dir) == "" {
		t.Fatal("the planted cache is not one the loader accepts")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestPlantedHostedCacheIsNeverReadByTests$", "-test.count=1")
	cmd.Env = append(os.Environ(), plantedChildEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "planted-child: rules checked") {
		t.Fatalf("re-run with the planted home: %v\n%s", err, out)
	}
}
