package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// withDuplicateName copies the first member cast of raw under a second player
// id sharing the member's name, so the first pull's roster has the name twice.
func withDuplicateName(t *testing.T, raw []byte) []byte {
	t.Helper()
	var out []byte
	added := false
	for _, l := range bytes.SplitAfter(raw, []byte("\n")) {
		out = append(out, l...)
		if !added && bytes.Contains(l, []byte("SPELL_CAST_SUCCESS")) && bytes.Contains(l, []byte("Player-999-FA001ABC")) {
			out = append(out, bytes.ReplaceAll(l, []byte("Player-999-FA001ABC"), []byte("Player-999-FA009ABC"))...)
			added = true
		}
	}
	if !added {
		t.Fatal("control: no member cast to copy")
	}
	return out
}

// raidDuplicateNameLog is the upload fixture log with a second player who
// shares the member's name under another player id, in the same pull.
func raidDuplicateNameLog(t *testing.T, game string) (string, []byte) {
	t.Helper()
	path, raw := raidAutoLog(t, game)
	out := withDuplicateName(t, raw)
	if err := os.WriteFile(path, out, 0600); err != nil {
		t.Fatal(err)
	}
	raidAutoQuiet(t, path)
	return path, out
}

// #163 (c): upload-only never queues a log the server cannot score. The
// app's scoring writes no night file for a duplicate roster name, and the
// worker runs the same encoder and fails the whole log (raidworker Analyze),
// so the action refuses the log and says why instead of promising a score.
func TestUploadOnlyRefusesALogTheNightFileRefuses(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, raw := raidDuplicateNameLog(t, game)
	pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
	if err != nil {
		t.Fatalf("control: scoring refused the whole log: %v", err)
	}
	refusedByScoring := false
	for _, p := range pages {
		if len(p.NightFile.Bytes) != 0 {
			t.Fatal("control: scoring wrote a night file for a duplicate roster name")
		}
		refusedByScoring = refusedByScoring || strings.Contains(p.NightFileError, "duplicate roster identity")
	}
	if !refusedByScoring {
		t.Fatal("control: scoring did not refuse the night file for its roster")
	}
	if in, _, err := b.uploadOnlyInput(path); err == nil || in.Found != nil || !strings.Contains(err.Error(), "duplicate roster identity") || !strings.Contains(err.Error(), "Process on this PC") {
		t.Fatalf("find pass: %+v %v", in.Found, err)
	}
	m, f, dir := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlyRole(f, "officer")
	if _, err := raidUploadOnlyCall(b, path); err == nil || !strings.Contains(err.Error(), "duplicate roster identity") {
		t.Fatalf("upload-only action: %v", err)
	}
	if raidUploadOnlyJobs(t, dir) != 0 || raidUploadOnlyCalls(f, "/api/raid-logs") != 0 {
		t.Fatal("a log the night file refuses was queued")
	}
}

// One refused night refuses the whole log, also when its other nights would
// score: the worker fails the log as a whole.
func TestUploadOnlyOneRefusedNightRefusesTheLog(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, first := raidAutoLog(t, game)
	raidLoggerNightsLog(t, path, first, []string{"Alia-PvP-EU", "Alia-PvP-EU"})
	clean, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if in, _, err := b.uploadOnlyInput(path); err != nil || in.Found == nil || len(in.Found.NightIDs) != 2 {
		t.Fatalf("control: two clean nights: %+v %v", in.Found, err)
	}
	if err := os.WriteFile(path, withDuplicateName(t, clean), 0600); err != nil {
		t.Fatal(err)
	}
	raidAutoQuiet(t, path)
	if in, _, err := b.uploadOnlyInput(path); err == nil || in.Found != nil || !strings.Contains(err.Error(), "duplicate roster identity") {
		t.Fatalf("one refused night of two: %+v %v", in.Found, err)
	}
}

// The done line reports what the client knows: the raw log was accepted. It
// makes no claim that the site scores or publishes the night, nor when, and
// (buiden, #170 5) none that it has not scored it yet: a raw the site
// already had may be scored.
func TestUploadOnlyDoneLineClaimsNoPublication(t *testing.T) {
	for _, claim := range []string{"scor", "within", "minute", "publish", "yet"} {
		if strings.Contains(strings.ToLower(upload.UploadOnlyDone), claim) {
			t.Errorf("done line %q claims %q", upload.UploadOnlyDone, claim)
		}
	}
	if !strings.Contains(upload.UploadOnlyDone, "uploaded") {
		t.Errorf("done line %q does not say the log was uploaded", upload.UploadOnlyDone)
	}
}
