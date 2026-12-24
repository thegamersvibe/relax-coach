package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type raidLogFile struct {
	Path     string
	Modified time.Time // the start in the log's name, else its last write
	Started  bool      // Modified is that start
	Bytes    int64
}

// raidLogArchive is the folder inside Logs where the Warcraft Logs (Archon) app
// moves combat logs, as Archive-[<UTC time>-]WoWCombatLog*.txt.
const raidLogArchive = "warcraftlogsarchive"

var raidArchivedLog = regexp.MustCompile(`^Archive-(?:(\d{8}T\d{6})Z-)?WoWCombatLog(?:-(\d{6}_\d{6}))?.*\.txt$`)
var raidLiveLog = regexp.MustCompile(`^WoWCombatLog-(\d{6}_\d{6}).*\.txt$`)

// raidLogStart reads the local start time the game writes in a log's name.
func raidLogStart(stamp string) (time.Time, bool) {
	when, err := time.ParseInLocation("010206_150405", stamp, time.Local)
	return when, err == nil
}

// raidLogChoices reads only the selected installation, never a global search:
// its Logs folder and the Warcraft Logs archive inside it. The newest file is
// first. Equal timestamps use the path for deterministic ordering.
func raidLogChoices(installation string) ([]raidLogFile, error) {
	files, _, err := raidLogChoicesWithReadDir(installation, os.ReadDir)
	if err != nil {
		return nil, err
	}
	// Most players have no archive; one that cannot be read hides no live log.
	folder := filepath.Join(installation, "Logs", raidLogArchive)
	entries, _ := os.ReadDir(folder)
	for _, entry := range entries {
		stamp := raidArchivedLog.FindStringSubmatch(entry.Name())
		if stamp == nil {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		// Archiving resets the file's own time, so only the time in its name
		// can place it. The archiver always writes one; skip a file without it.
		// Its UTC time is when the log was last written, not when it was moved.
		when, started := raidLogStart(stamp[2])
		if !started {
			if when, err = time.Parse("20060102T150405", stamp[1]); err != nil {
				continue
			}
		}
		files = append(files, raidLogFile{Path: filepath.Join(folder, entry.Name()), Modified: when, Started: started, Bytes: info.Size()})
	}
	sortRaidLogs(files)
	return files, nil
}

func sortRaidLogs(files []raidLogFile) {
	sort.Slice(files, func(i, j int) bool {
		if files[i].Modified.Equal(files[j].Modified) {
			return files[i].Path < files[j].Path
		}
		return files[i].Modified.After(files[j].Modified)
	})
}

// raidNoLogText says where the app looked and the usual reason nothing is there.
func raidNoLogText(installation string) string {
	return fmt.Sprintf("No combat log found in %s. The game writes one only while combat logging is on, and the Warcraft Logs (Archon) app can move old logs to %s and later delete them.", filepath.Join(installation, "Logs"), raidLogArchive)
}

// raidLogFound describes what Open newest log would open, or why it can't.
func raidLogFound(installation string) string {
	if installation == "" {
		return ""
	}
	files, err := raidLogChoices(installation)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "The game's Logs folder could not be read: " + err.Error()
	}
	if len(files) == 0 {
		return raidNoLogText(installation)
	}
	when := "last written"
	if files[0].Started {
		when = "started"
	}
	return fmt.Sprintf("Newest combat log found: %s (%s %s, %.1f MB). Choose Open newest log to score it.", filepath.Base(files[0].Path), when, files[0].Modified.Local().Format("2 Jan 2006 15:04"), float64(files[0].Bytes)/1e6)
}

// raidPickerStart is where the combat-log picker opens: the folder and name of
// the newest log, else the closest existing folder to where logs belong.
func raidPickerStart(installation string) (folder, file string) {
	if installation == "" {
		return "", ""
	}
	if files, err := raidLogChoices(installation); err == nil && len(files) > 0 {
		return filepath.Dir(files[0].Path), filepath.Base(files[0].Path)
	}
	for _, folder := range []string{filepath.Join(installation, "Logs"), installation} {
		if info, err := os.Stat(folder); err == nil && info.IsDir() {
			return folder, ""
		}
	}
	return "", ""
}

// The report counts failed metadata reads separately from an unreadable folder.
// The injected read is local to the call; no process-global test hook is needed.
func raidLogChoicesWithReadDir(installation string, readDir func(string) ([]os.DirEntry, error)) ([]raidLogFile, int, error) {
	folder := filepath.Join(installation, "Logs")
	entries, err := readDir(folder)
	if err != nil {
		return nil, 0, err
	}
	skipped := 0
	var files []raidLogFile
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "WoWCombatLog") || !strings.HasSuffix(name, ".txt") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			skipped++
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		file := raidLogFile{Path: filepath.Join(folder, name), Modified: info.ModTime(), Bytes: info.Size()}
		// A log moved back from the archive has a reset file time, so the
		// start in the name goes first. A start still to come was written by a
		// PC with a wrong clock, so the last write counts.
		if stamp := raidLiveLog.FindStringSubmatch(name); stamp != nil {
			if when, ok := raidLogStart(stamp[1]); ok && !when.After(time.Now()) {
				file.Modified, file.Started = when, true
			}
		}
		files = append(files, file)
	}
	sortRaidLogs(files)
	return files, skipped, nil
}

// openRaidLog returns a read-only stream; the caller closes it and adapts its
// decoder to fights.Read. A manual path bypasses discovery (including its errors).
// Opening never turns on logging or rotates, moves, truncates or deletes a log.
func openRaidLog(installation, manual string) (*os.File, error) {
	path := manual
	if path == "" {
		files, err := raidLogChoices(installation)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if len(files) == 0 {
			return nil, errors.New(raidNoLogText(installation))
		}
		path = files[0].Path
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("combat log must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("combat log must be a regular file")
	}
	return f, nil
}
