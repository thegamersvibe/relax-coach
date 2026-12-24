package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestRaidLogDiscoveryNewestAndRotated(t *testing.T) {
	root := t.TempDir()
	logs := filepath.Join(root, "Logs")
	if err := os.Mkdir(logs, 0700); err != nil {
		t.Fatal(err)
	}
	names := []string{"WoWCombatLog-old.txt", "WoWCombatLog.txt", "WoWCombatLog-new.txt", "Other.txt", "WoWCombatLog.csv"}
	for i, name := range names {
		p := filepath.Join(logs, name)
		if err := os.WriteFile(p, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(int64(i+1), 0)
		if err := os.Chtimes(p, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(logs, "WoWCombatLog-folder.txt"), 0700); err != nil {
		t.Fatal(err)
	}
	choices, err := raidLogChoices(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(choices) != 3 || filepath.Base(choices[0].Path) != "WoWCombatLog-new.txt" || filepath.Base(choices[1].Path) != "WoWCombatLog.txt" {
		t.Fatalf("choices=%v", choices)
	}
	f, err := openRaidLog(root, "")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil || string(data) != "WoWCombatLog-new.txt" {
		t.Fatal("not newest")
	}
}
func TestRaidLogManualPathAndFailures(t *testing.T) {
	root := t.TempDir()
	manual := filepath.Join(root, "invented archive.log")
	if err := os.WriteFile(manual, []byte("invented"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := openRaidLog(filepath.Join(root, "absent installation"), manual)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(f)
	f.Close()
	if err != nil || string(b) != "invented" {
		t.Fatal("manual path ignored")
	}
	for _, p := range []string{root, filepath.Join(root, "missing")} {
		if f, err := openRaidLog(root, p); err == nil {
			f.Close()
			t.Fatal("accepted nonfile")
		}
	}
	if _, err := raidLogChoices(root); err == nil {
		t.Fatal("missing Logs accepted")
	}
	if _, err := openRaidLog(root, ""); err == nil || err.Error() != raidNoLogText(root) {
		t.Fatalf("missing Logs shows %v", err)
	}
	if err := os.Mkdir(filepath.Join(root, "Logs"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := openRaidLog(root, ""); err == nil {
		t.Fatal("empty folder accepted")
	}
}

type failingRaidEntry struct{ os.DirEntry }

func (failingRaidEntry) Info() (os.FileInfo, error) { return nil, os.ErrNotExist }
func TestRaidLogInfoFailureSkipsOne(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"WoWCombatLog-good.txt", "WoWCombatLog-gone.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("synthetic"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	entries[0] = failingRaidEntry{entries[0]}
	files, skipped, err := raidLogChoicesWithReadDir(root, func(string) ([]os.DirEntry, error) { return entries, nil })
	if err != nil || skipped != 1 || len(files) != 1 || filepath.Base(files[0].Path) != "WoWCombatLog-good.txt" {
		t.Fatalf("files=%d skipped=%d err=%v", len(files), skipped, err)
	}
}

func TestRaidLogEqualTimesAreDeterministic(t *testing.T) {
	root := t.TempDir()
	logs := filepath.Join(root, "Logs")
	if err := os.Mkdir(logs, 0700); err != nil {
		t.Fatal(err)
	}
	stamp := time.Unix(100, 0)
	for _, name := range []string{"WoWCombatLog-z.txt", "WoWCombatLog-a.txt"} {
		p := filepath.Join(logs, name)
		if err := os.WriteFile(p, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	got, err := raidLogChoices(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || filepath.Base(got[0].Path) != "WoWCombatLog-a.txt" {
		t.Fatal("unstable tie")
	}
}

// The date in a log's name is local time and says when the log started. It
// places the log even when its file time was reset, live or archived.
func TestRaidLogNameDatePlacesLog(t *testing.T) {
	zone := time.Local
	time.Local = time.FixedZone("test", 4*3600+1800) // CI may run in UTC
	t.Cleanup(func() { time.Local = zone })
	root := t.TempDir()
	logs := filepath.Join(root, "Logs")
	archive := filepath.Join(logs, "warcraftlogsarchive")
	if err := os.MkdirAll(archive, 0700); err != nil {
		t.Fatal(err)
	}
	reset := time.Date(2026, 1, 20, 12, 0, 0, 0, time.UTC)
	write := func(folder, name string, stamp time.Time) {
		t.Helper()
		p := filepath.Join(folder, name)
		if err := os.WriteFile(p, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	first := func(name string, when time.Time, text string) {
		t.Helper()
		got, err := raidLogChoices(root)
		if err != nil || len(got) == 0 || filepath.Base(got[0].Path) != name || !got[0].Modified.Equal(when) {
			t.Fatalf("choices=%v err=%v, want %s at %s first", got, err, name, when)
		}
		if found := raidLogFound(root); !strings.Contains(found, name+" ("+text+", ") {
			t.Fatal(found)
		}
	}
	write(archive, "Archive-20260104T203000Z-WoWCombatLog-010426_200000.txt", reset)
	first("Archive-20260104T203000Z-WoWCombatLog-010426_200000.txt", time.Date(2026, 1, 4, 15, 30, 0, 0, time.UTC), "started 4 Jan 2026 20:00")
	// An older log moved back by hand, with the file time archiving gave it.
	write(logs, "WoWCombatLog-010226_200000.txt", reset)
	first("Archive-20260104T203000Z-WoWCombatLog-010426_200000.txt", time.Date(2026, 1, 4, 15, 30, 0, 0, time.UTC), "started 4 Jan 2026 20:00")
	// Without a usable date in the name, the last write counts.
	write(archive, "Archive-20260105T203000Z-WoWCombatLog.txt", reset)
	first("Archive-20260105T203000Z-WoWCombatLog.txt", time.Date(2026, 1, 5, 20, 30, 0, 0, time.UTC), "last written 6 Jan 2026 01:00")
	for i, name := range []string{"WoWCombatLog.txt", "WoWCombatLog-023026_200000.txt"} {
		written := time.Date(2026, 1, 6+i, 18, 0, 0, 0, time.UTC)
		write(logs, name, written)
		first(name, written, "last written "+written.In(time.Local).Format("2 Jan 2006 15:04"))
	}
}

// A PC whose clock was wrong can write a start that is still to come. That log
// is placed by its last write, not first until the date has passed.
func TestRaidLogFutureNameDateUsesLastWrite(t *testing.T) {
	root := t.TempDir()
	logs := filepath.Join(root, "Logs")
	if err := os.MkdirAll(logs, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	name := func(start time.Time) string {
		return "WoWCombatLog-" + start.Format("010206_150405") + ".txt"
	}
	future, recent := name(now.AddDate(1, 0, 0)), name(now.Add(-24*time.Hour))
	check := func(written time.Time, want ...string) {
		t.Helper()
		if err := os.Chtimes(filepath.Join(logs, future), written, written); err != nil {
			t.Fatal(err)
		}
		got, err := raidLogChoices(root)
		if err != nil || len(got) != 2 || filepath.Base(got[0].Path) != want[0] || filepath.Base(got[1].Path) != want[1] {
			t.Fatalf("choices=%v err=%v, want %v", got, err, want)
		}
		for _, file := range got {
			if filepath.Base(file.Path) == future && (file.Started || !file.Modified.Equal(written)) {
				t.Fatalf("%+v, want last written %s", file, written)
			}
		}
	}
	for _, file := range []string{future, recent} {
		if err := os.WriteFile(filepath.Join(logs, file), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	check(now.Add(-48*time.Hour), recent, future)
	check(now.Add(-time.Hour), future, recent)
	if found := raidLogFound(root); !strings.Contains(found, future+" (last written ") {
		t.Fatal(found)
	}
}

// The Warcraft Logs app moves logs into Logs/warcraftlogsarchive, renames them
// and resets their file time.
func TestRaidLogArchiveDiscovery(t *testing.T) {
	root := t.TempDir()
	archive := filepath.Join(root, "Logs", "warcraftlogsarchive")
	if err := os.MkdirAll(archive, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(folder, name string, stamp time.Time) {
		p := filepath.Join(folder, name)
		if err := os.WriteFile(p, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	archived := time.Date(2026, 1, 9, 12, 0, 0, 0, time.Local)
	write(archive, "Archive-WoWCombatLog-010226_200000.txt", archived)
	write(archive, "Archive-WoWCombatLog-010426_200000.txt", archived)
	write(archive, "Archive-20260101T000000Z-WoWCombatLog.txt", archived)
	write(archive, "Archive-Other.txt", archived)
	write(archive, "Archive-WoWCombatLog-023026_200000.txt", archived) // no such date
	write(archive, "Archive-WoWCombatLog-undated.txt", archived)
	check := func(want ...string) {
		t.Helper()
		got, err := raidLogChoices(root)
		if err != nil || len(got) != len(want) {
			t.Fatalf("choices=%v err=%v", got, err)
		}
		for i := range want {
			if filepath.Base(got[i].Path) != want[i] {
				t.Fatalf("choice %d = %s, want %s", i, got[i].Path, want[i])
			}
		}
	}
	check("Archive-WoWCombatLog-010426_200000.txt", "Archive-WoWCombatLog-010226_200000.txt", "Archive-20260101T000000Z-WoWCombatLog.txt")
	if folder, file := raidPickerStart(root); folder != archive || file != "Archive-WoWCombatLog-010426_200000.txt" {
		t.Fatalf("picker starts at %s, %s", folder, file)
	}
	// Archived later, but logged earlier than the live log.
	write(filepath.Join(root, "Logs"), "WoWCombatLog-010526_200000.txt", time.Date(2026, 1, 5, 23, 0, 0, 0, time.Local))
	check("WoWCombatLog-010526_200000.txt", "Archive-WoWCombatLog-010426_200000.txt", "Archive-WoWCombatLog-010226_200000.txt", "Archive-20260101T000000Z-WoWCombatLog.txt")
	if text := raidLogFound(root); !strings.Contains(text, "WoWCombatLog-010526_200000.txt") || !strings.Contains(text, "started 5 Jan 2026 20:00") {
		t.Fatal(text)
	}
}

func TestRaidLogPickerStartWithoutLogs(t *testing.T) {
	root := t.TempDir()
	if folder, file := raidPickerStart(root); folder != root || file != "" {
		t.Fatalf("no Logs folder: %s, %s", folder, file)
	}
	logs := filepath.Join(root, "Logs")
	if err := os.Mkdir(logs, 0700); err != nil {
		t.Fatal(err)
	}
	if folder, file := raidPickerStart(root); folder != logs || file != "" {
		t.Fatalf("empty Logs folder: %s, %s", folder, file)
	}
	if folder, file := raidPickerStart(filepath.Join(root, "absent")); folder != "" || file != "" {
		t.Fatalf("absent game: %s, %s", folder, file)
	}
	unreadable := t.TempDir()
	if err := os.WriteFile(filepath.Join(unreadable, "Logs"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if text := raidLogFound(unreadable); runtime.GOOS != "windows" && !strings.Contains(text, "could not be read") {
		t.Fatal(text)
	}
	page, err := renderRaidScreenFor(root, raidScreen{})
	if err != nil || !strings.Contains(page, "No combat log found in") {
		t.Fatalf("page does not say the folder is empty: %v", err)
	}
	if page, err := renderRaidScreenFor("", raidScreen{}); err != nil || strings.Contains(page, `id="raid-log-found"`) {
		t.Fatalf("no game folder, but the page reports a search: %v", err)
	}
}
