package fights

import (
	"fmt"
	"os"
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
