package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// raidDuplicateNameLog is the upload fixture log with a second player who
// shares the member's name under another player id, in the same pull.
func raidDuplicateNameLog(t *testing.T, game string) (string, []byte) {
	t.Helper()
	path, raw := raidAutoLog(t, game)
	lines := bytes.SplitAfter(raw, []byte("\n"))
	var out []byte
	added := false
	for _, l := range lines {
		out = append(out, l...)
		if !added && bytes.Contains(l, []byte("SPELL_CAST_SUCCESS")) && bytes.Contains(l, []byte("Player-999-FA001ABC")) {
			out = append(out, bytes.ReplaceAll(l, []byte("Player-999-FA001ABC"), []byte("Player-999-FA009ABC"))...)
			added = true
		}
	}
	if !added {
		t.Fatal("control: no member cast to copy")
	}
	if err := os.WriteFile(path, out, 0600); err != nil {
		t.Fatal(err)
	}
	raidAutoQuiet(t, path)
	return path, out
}

// #163 (c): upload-only never names a night the night file refuses. The app's
// scoring writes no night file for a duplicate roster name, and the worker
// runs the same encoder, so the find pass does not queue that night: the
// action says why instead of promising a score.
func TestUploadOnlySkipsANightTheNightFileRefuses(t *testing.T) {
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
	in, notices, err := b.uploadOnlyInput(path)
	if err != nil {
		t.Fatal(err)
	}
	if in.Found != nil {
		t.Fatalf("find pass queued a night the night file refuses: %+v", in.Found)
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "not queued") || !strings.Contains(notices[0], "duplicate roster identity") {
		t.Fatalf("notices %q", notices)
	}
	m, f, dir := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlyRole(f, "officer")
	if _, err := raidUploadOnlyCall(b, path); err == nil || !strings.Contains(err.Error(), "duplicate roster identity") {
		t.Fatalf("upload-only action: %v", err)
	}
	if raidUploadOnlyJobs(t, dir) != 0 || raidUploadOnlyCalls(f, "/api/raid-logs") != 0 {
		t.Fatal("a night the night file refuses was queued")
	}
}

// The done line reports what the client knows: the raw log was accepted. It
// makes no claim that the site scores or publishes the night, nor when.
func TestUploadOnlyDoneLineClaimsNoPublication(t *testing.T) {
	for _, claim := range []string{"scores this night", "within", "minute", "published", "is scored"} {
		if strings.Contains(strings.ToLower(upload.UploadOnlyDone), claim) {
			t.Errorf("done line %q claims %q", upload.UploadOnlyDone, claim)
		}
	}
	if !strings.Contains(upload.UploadOnlyDone, "uploaded") {
		t.Errorf("done line %q does not say the log was uploaded", upload.UploadOnlyDone)
	}
}
