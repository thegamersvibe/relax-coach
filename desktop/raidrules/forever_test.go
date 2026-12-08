package raidrules

import (
	"errors"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestOptionalForeverRuntime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "baseline-forever.json")
	noFile := cachedWithBaseline(embedded, func() (string, error) { return path, nil })
	got, err := noFile()
	if err != nil {
		t.Fatal(err)
	}
	want, err := cached(embedded)()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatal("missing override changed embedded config")
	}
	b, err := os.ReadFile("../internal/raid/cfg/testdata/baseline-forever-synthetic.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	load := cachedWithBaseline(embedded, func() (string, error) { return path, nil })
	got, err = load()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := got.ForeverCell(3062, "WARRIOR.fury", "dps"); !ok {
		t.Fatal("disk cell absent")
	}
	if err = os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	next, err := load()
	if err != nil || !reflect.DeepEqual(got, next) {
		t.Fatal("config changed mid-process", err)
	}
	fail := cachedWithBaseline(embedded, func() (string, error) { return path, nil })
	if _, err = fail(); !errors.Is(err, cfg.ErrForeverBaseline) {
		t.Fatal("malformed file not refused", err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err = fail(); !errors.Is(err, cfg.ErrForeverBaseline) {
		t.Fatal("first error lost")
	}
}
func TestForeverPathSelection(t *testing.T) {
	config := t.TempDir() // no hosted cache: never this PC's real app data
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("APPDATA", config)
	t.Setenv("HOME", config)
	t.Setenv("RELAX_RAID_BASELINE_PATH", "private-synthetic.json")
	got, err := baselinePath()
	if err != nil || got != "private-synthetic.json" {
		t.Fatal("explicit path ignored", err)
	}
	t.Setenv("RELAX_RAID_BASELINE_PATH", "")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	got, err = baselinePath()
	if err != nil || got != filepath.Join(filepath.Dir(exe), "rules", "raid", "baseline-forever.json") {
		t.Fatal("not exe-relative", err)
	}
}
