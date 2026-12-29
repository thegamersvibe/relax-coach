package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/wclog"
)

// raidGrownLaterNights is one followed by two later raids on another character,
// so that character's nights are the larger group.
func raidGrownLaterNights(t *testing.T, one, night []byte) []byte {
	t.Helper()
	var meta struct{ Loggers []string }
	if json.Unmarshal(night, &meta) != nil || len(meta.Loggers) != 1 {
		t.Fatal("the queued night names no logger")
	}
	raw := bytes.Clone(one)
	for _, day := range []string{"12/10/2026", "12/11/2026"} {
		l := bytes.ReplaceAll(one, []byte("12/9/2026"), []byte(day))
		l = bytes.ReplaceAll(l, []byte(meta.Loggers[0]), []byte("P2-PvP-EU"))
		raw = append(raw, bytes.ReplaceAll(l, []byte("Player-999-FA001ABC"), []byte("Player-999-FA002ABC"))...)
	}
	return raw
}

const raidGrownLeftOut = "WoWCombatLog-synthetic.txt was scored again before its upload. Night 9 Dec 2026 not queued: logged by a different character than the rest of this log."

// A queued night the longer log's upload leaves out is named to the user, and
// still is once that upload is done, after a restart too, until the log is
// opened by hand, which says it on the page.
func TestRaidGrownLogNamesTheNightLeftOut(t *testing.T) {
	game, a, first := raidOpeningFixture(t)
	path, one := raidAutoLog(t, game)
	m, f, stateDir := raidAutoUploads(t, first, true, true)
	b := newNativeBridge(a, true, nativeServices{uploads: m})
	t.Cleanup(b.Close)
	raidCallHTML(t, b, "raidOpen", path)
	_, in := raidAutoQueued(t, stateDir)
	if err := os.WriteFile(path, raidGrownLaterNights(t, one, in.Nights[0].Bytes), 0600); err != nil {
		t.Fatal(err)
	}
	raidAutoQuiet(t, path)
	m.Start()
	raidAutoWait(t, func() bool { s := m.Status(); return !s.Busy && s.Pending == 0 })
	if s := m.Status(); s.PackMessage != raidGrownLeftOut || !strings.HasPrefix(s.Message, "Raw combat log uploaded and confirmed.") {
		t.Fatalf("the night left out is not named: %+v", s)
	}
	f.mu.Lock()
	sent := len(f.nights)
	f.mu.Unlock()
	if sent != 2 {
		t.Fatalf("%d nights sent, want 2", sent)
	}
	m.Close()
	next, _, err := newGuildUploads(f.server.URL, stateDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(next.Close)
	if s := next.Status(); s.PackMessage != raidGrownLeftOut {
		t.Fatalf("lost by a restart: %+v", s)
	}
	b.services.uploads = next
	if html := raidCallHTML(t, b, "raidOpen", path); !strings.Contains(html, "Night 9 Dec 2026 not queued") {
		t.Fatal("the page does not name the night")
	}
	if s := next.Status(); s.PackMessage != "" {
		t.Fatalf("still shown after opening the log: %+v", s)
	}
}

// A night whose file is refused has no saved file to queue. The automatic score
// names it with the reason, next to the night it uploads and when none is left.
func TestRaidGrownLogNamesTheRefusedNight(t *testing.T) {
	const refused = "Night %s not queued: its night file was refused (result: missing or duplicate roster identity)."
	for _, only := range []bool{false, true} {
		game, a, first := raidOpeningFixture(t)
		path, short := raidAutoLog(t, game)
		m, f, stateDir := raidAutoUploads(t, first, true, true)
		b := newNativeBridge(a, true, nativeServices{uploads: m})
		t.Cleanup(b.Close)
		// A second raid with two players of one name.
		grown := append(bytes.Clone(short), bytes.ReplaceAll(withDuplicateName(t, short), []byte("12/9/2026"), []byte("12/10/2026"))...)
		if only { // the second player appears after the queued night's boss
			leave := bytes.LastIndexByte(short[:len(short)-1], '\n') + 1
			end := bytes.LastIndexByte(short[:leave-1], '\n') + 1
			at := bytes.Index(short[end:leave], []byte("  "))
			grown = nil
			for _, l := range bytes.SplitAfter(short, []byte("\n")) {
				if bytes.Contains(l, []byte("SWING_DAMAGE_LANDED")) {
					l = bytes.ReplaceAll(l[bytes.Index(l, []byte("  ")):], []byte("Player-999-FA001ABC"), []byte("Player-999-FA009ABC"))
					grown = append(append(append(bytes.Clone(short[:leave]), short[end:end+at]...), l...), short[leave:]...)
				}
			}
			short = short[:leave]
			if err := os.WriteFile(path, short, 0600); err != nil {
				t.Fatal(err)
			}
		}
		raidCallHTML(t, b, "raidOpen", path)
		raidAutoQueued(t, stateDir)
		if err := os.WriteFile(path, grown, 0600); err != nil {
			t.Fatal(err)
		}
		raidAutoQuiet(t, path)
		m.Start()
		raidAutoWait(t, func() bool {
			s := m.Status()
			return !s.Busy && (s.Pending == 0 || strings.Contains(s.Message, "stopped"))
		})
		m.Close()
		s := m.Status()
		f.mu.Lock()
		sent := len(f.nights)
		f.mu.Unlock()
		if only {
			if want := fmt.Sprintf(refused, "9 Dec 2026"); s.Pending != 1 || !strings.Contains(s.Message, want) || sent != 0 {
				t.Errorf("the only night: %d sent, %+v", sent, s)
			}
		} else if want := "WoWCombatLog-synthetic.txt was scored again before its upload. " + fmt.Sprintf(refused, "10 Dec 2026"); s.PackMessage != want || s.Pending != 0 || sent != 1 {
			t.Errorf("one night of two: %d sent, %+v", sent, s)
		}
	}
}

// Upload-only names the nights it leaves out too.
func TestRaidGrownUploadOnlyNamesTheNightLeftOut(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, one := raidAutoLog(t, game)
	raidAutoUploads(t, b, true, true)
	old, _, err := b.uploadOnlyInput(path)
	if err != nil || old.Found == nil {
		t.Fatal("no upload-only input", err)
	}
	night, _ := json.Marshal(map[string]any{"loggers": []string{old.Found.Logger}})
	if err := os.WriteFile(path, raidGrownLaterNights(t, one, night), 0600); err != nil {
		t.Fatal(err)
	}
	in, notices, err := b.rescoreGrownLog(context.Background(), old)
	if err != nil || in.Found == nil || len(in.Found.NightIDs) != 2 || len(notices) != 1 || !strings.Contains(raidGrownLeftOut, notices[0]) {
		t.Fatalf("%+v %q %v", in, notices, err)
	}
}

// The scorer's own check, on the bytes it scored: another log at the path is
// neither saved nor returned, for a scored and an upload-only job.
func TestRaidRescoreRefusesAnotherLog(t *testing.T) {
	for _, mode := range []string{"another", "imported"} {
		for _, only := range []bool{false, true} {
			game, _, b := raidOpeningFixture(t)
			path, short := raidAutoLog(t, game)
			_, _, stateDir := raidAutoUploads(t, b, true, true)
			raidCallHTML(t, b, "raidOpen", path)
			_, old := raidAutoQueued(t, stateDir)
			if only {
				var err error
				if old, _, err = b.uploadOnlyInput(path); err != nil || old.Found == nil {
					t.Fatal("no upload-only input", err)
				}
			}
			want, now := upload.ErrSourceChanged, bytes.ReplaceAll(short, []byte("12/9/2026"), []byte("12/11/2026"))
			if mode == "imported" { // even behind the scored bytes
				want, now = errRaidRebuiltUpload, append(bytes.Clone(short), "12/9/2026 23:05:00.0003  "+wclog.Marker+",synthetic\n"...)
			}
			if err := os.WriteFile(path, now, 0600); err != nil {
				t.Fatal(err)
			}
			raids := filepath.Join(filepath.Dir(configPath()), "raids")
			before := raidGrownFiles(t, raids)
			in, _, err := b.rescoreGrownLog(context.Background(), old)
			if !errors.Is(err, want) || len(in.Nights) != 0 || in.Found != nil {
				t.Errorf("%s, upload-only %t: %+v %v", mode, only, in, err)
			}
			if after := raidGrownFiles(t, raids); after != before {
				t.Errorf("%s, upload-only %t: saved files changed", mode, only)
			}
		}
	}
}

func raidGrownFiles(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := ""
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out += e.Name() + " " + raidUploadHash(data) + "\n"
	}
	return out
}

// Another quiet log moved into place after the worker's check and before the
// scorer opens the path: the upload stops with a clear error, nothing is sent.
func TestRaidGrownLogSwappedBeforeScoring(t *testing.T) {
	game, a, first := raidOpeningFixture(t)
	path, short := raidAutoLog(t, game)
	m, f, _ := raidAutoUploads(t, first, true, true)
	b := newNativeBridge(a, true, nativeServices{uploads: m})
	t.Cleanup(b.Close)
	raidCallHTML(t, b, "raidOpen", path)
	other := filepath.Join(filepath.Dir(path), "archive.txt")
	for p, data := range map[string][]byte{path: append(bytes.Clone(short), '\n'), other: bytes.ReplaceAll(short, []byte("12/9/2026"), []byte("12/11/2026"))} {
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		raidAutoQuiet(t, p)
	}
	swapped := false
	a.mu.Lock()
	clock := a.raidNow // read while the scorer admits the account
	a.raidNow = func() time.Time {
		if !swapped {
			swapped = true
			if err := os.Rename(other, path); err != nil {
				t.Error(err)
			}
		}
		return clock()
	}
	a.mu.Unlock()
	m.Start()
	raidAutoWait(t, func() bool {
		s := m.Status()
		return !s.Busy && (s.Pending == 0 || strings.Contains(s.Message, "stopped"))
	})
	m.Close()
	s := m.Status()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !swapped || s.Pending != 1 || !strings.HasPrefix(s.Message, upload.ErrSourceChanged.Error()) || len(f.nights) != 0 || len(f.raw) != 0 {
		t.Fatalf("swapped %t, %d nights and %d logs sent, %+v", swapped, len(f.nights), len(f.raw), s)
	}
}
