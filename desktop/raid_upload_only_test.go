package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// raidUploadOnlyRole makes the fixture site answer /me with role.
func raidUploadOnlyRole(f *raidUploadServer, role string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.extension = func(w http.ResponseWriter, r *http.Request, _ []byte) bool {
		if r.URL.Path != "/api/companion/me" {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"role": role, "isOfficer": role == "officer" || role == "admin"})
		return true
	}
}

func raidUploadOnlyCalls(f *raidUploadServer, prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.Contains(c, prefix) {
			n++
		}
	}
	return n
}

func raidUploadOnlyJobs(t *testing.T, dir string) int {
	t.Helper()
	var state struct{ Jobs []json.RawMessage }
	data, err := os.ReadFile(filepath.Join(dir, "upload-state.json"))
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil || json.Unmarshal(data, &state) != nil {
		t.Fatal("upload state", err)
	}
	return len(state.Jobs)
}

func raidUploadOnlyCall(b *nativeBridge, path string) (nativeUploadStatus, error) {
	arg, _ := json.Marshal(path)
	v, err := b.Call("uploadRaidLog", []json.RawMessage{arg})
	if err != nil {
		return nativeUploadStatus{}, err
	}
	s, _ := v.(nativeUploadStatus)
	return s, nil
}

// This release ships with server scoring off: no upload-only action, nothing
// starts, and a scored upload ends on today's line, never the upload-only one.
func TestUploadOnlyOffKeepsTodaysUpload(t *testing.T) {
	if upload.ServerScoringLive {
		t.Skip("flag-on build (-tags serverscoringlive)")
	}
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	m, f, dir := raidAutoUploads(t, b, true, true)
	raidUploadOnlyRole(f, "officer")
	if s := b.uploadStatus(); s.ServerScoring {
		t.Fatal("status offers upload-only in a build with server scoring off")
	}
	if _, err := raidUploadOnlyCall(b, path); err == nil || err.Error() != raidUploadOnlyUnavailable {
		t.Fatalf("upload-only ran with server scoring off: %v", err)
	}
	if raidUploadOnlyCalls(f, "/") != 0 || raidUploadOnlyJobs(t, dir) != 0 {
		t.Fatal("refused upload-only touched the site or the queue")
	}
	raidCallHTML(t, b, "raidOpen", path)
	m.Start()
	raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy })
	if msg := m.Status().Message; msg == upload.UploadOnlyDone || !strings.Contains(msg, "Raw combat log uploaded") {
		t.Fatalf("scored upload ended on %q", msg)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.nights) != 1 {
		t.Fatal("today's scored upload lost its night file")
	}
}

// With server scoring live an officer's upload sends the raw log alone: no
// night file, no pack, and the one upload-only line at the end.
func TestUploadOnlyOfficerSendsRawWithNightIDs(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	m, f, dir := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlyRole(f, "officer")
	s, err := raidUploadOnlyCall(b, path)
	if err != nil || !s.ServerScoring || s.Pending != 1 {
		t.Fatalf("status %+v err %v", s, err)
	}
	_, in := raidAutoQueued(t, dir)
	if in.Path != path || len(in.Nights) != 0 || in.Found == nil || len(in.Found.NightIDs) != 1 {
		t.Fatalf("queued %+v", in)
	}
	if files, _ := filepath.Glob(filepath.Join(filepath.Dir(configPath()), "raids", "*")); len(files) != 0 {
		t.Fatalf("upload-only wrote local night files or pages: %v", files)
	}
	m.Start()
	raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy })
	if msg := m.Status().Message; msg != upload.UploadOnlyDone {
		t.Fatalf("finished on %q", msg)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	hash := raidUploadHash(raw)
	if !f.complete[hash] || len(f.nights) != 0 || !reflect.DeepEqual(f.manifests[hash].NightIDs, in.Found.NightIDs) {
		t.Fatalf("raw complete=%v nights=%d manifest ids=%v", f.complete[hash], len(f.nights), f.manifests[hash].NightIDs)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "/pack") || strings.Contains(c, "raid-nights") {
			t.Fatalf("upload-only called %s", c)
		}
	}
}

// Members are refused before anything starts: no find pass (a missing file is
// not even opened), no queue.
func TestUploadOnlyMembersRefused(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	for _, role := range []string{"member", "raider"} {
		m, f, dir := raidAutoUploads(t, b, true, true)
		m.SetServerScoring(true)
		raidUploadOnlyRole(f, role)
		for _, p := range []string{path, filepath.Join(game, "missing.txt")} {
			if _, err := raidUploadOnlyCall(b, p); err == nil || err.Error() != raidUploadOnlyOfficersOnly {
				t.Fatalf("%s: %v", role, err)
			}
		}
		if raidUploadOnlyJobs(t, dir) != 0 || m.Status().Pending != 0 || raidUploadOnlyCalls(f, "/api/raid-logs") != 0 {
			t.Fatalf("%s: a refused upload started", role)
		}
	}
}

// A log with no complete boss pull in a raid uploads nothing.
func TestUploadOnlyNoRaidNight(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	m, f, dir := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlyRole(f, "officer")
	logs := map[string][]byte{
		"trash only":     raidBossBoundaryLog(t, true, false, false, 1),
		"unfinished":     raidBossBoundaryLog(t, true, true, true, 1),
		"empty":          {},
		"not a raid log": []byte("hello\n"),
	}
	for name, raw := range logs {
		path := filepath.Join(game, "Logs", "WoWCombatLog-"+strings.ReplaceAll(name, " ", "-")+".txt")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := raidUploadOnlyCall(b, path); err == nil || err.Error() != raidUploadOnlyNoRaidNight {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if raidUploadOnlyJobs(t, dir) != 0 || raidUploadOnlyCalls(f, "/api/raid-logs") != 0 {
		t.Fatal("a log with no raid night was queued")
	}
}

// Off or unlinked uploads refuse before /me.
func TestUploadOnlyNeedsLinkedUploads(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	for _, c := range []struct{ linked, enabled bool }{{false, true}, {true, false}} {
		m, f, dir := raidAutoUploads(t, b, c.linked, c.enabled)
		m.SetServerScoring(true)
		if _, err := raidUploadOnlyCall(b, path); err == nil {
			t.Fatalf("%+v: upload-only accepted", c)
		}
		if raidUploadOnlyCalls(f, "/") != 0 || raidUploadOnlyJobs(t, dir) != 0 {
			t.Fatalf("%+v: touched the site or queue", c)
		}
	}
}

// The find pass refuses a log the app's scoring refuses: with a pull past the
// per-fight limit (raidMaxFightBytes, made small here) both refuse it with the
// same message, so upload-only never names a night the app and the worker
// would not score, and the find pass is held to the same memory bound.
func TestUploadOnlyFindPassKeepsTheFightLimit(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	if in, _, err := b.uploadOnlyInput(path); err != nil || in.Found == nil {
		t.Fatalf("control: the find pass named no night: %+v %v", in.Found, err)
	}
	if _, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules); err != nil {
		t.Fatalf("control: scoring refused the log: %v", err)
	}
	defer func(old int64) { raidMaxFightBytes = old }(raidMaxFightBytes)
	raidMaxFightBytes = 256
	_, want := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
	if want == nil || !strings.Contains(want.Error(), "was not scored") {
		t.Fatalf("scoring did not refuse a pull past the limit: %v", want)
	}
	in, _, err := b.uploadOnlyInput(path)
	if err == nil || err.Error() != want.Error() || in.Found != nil {
		t.Fatalf("find pass: found=%+v err=%v; scoring refused with %q", in.Found, err, want)
	}
}

// raidLoggerNightsLog is one night per logger ("" = no logger identified), as
// TestRaidAutoUploadSelectsLoggerGroup builds them.
func raidLoggerNightsLog(t *testing.T, path string, first []byte, loggers []string) []byte {
	t.Helper()
	loggerlessPath := filepath.Join(t.TempDir(), "loggerless.txt")
	raidOpeningLog(t, loggerlessPath, 99)
	loggerless, err := os.ReadFile(loggerlessPath)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	for i, logger := range loggers {
		night := loggerless
		if logger != "" {
			night = bytes.ReplaceAll(first, []byte("Alia-PvP-EU"), []byte(logger))
			night = bytes.ReplaceAll(night, []byte("Player-999-FA001ABC"), []byte(fmt.Sprintf("Player-999-FA%03dABC", i+1)))
		}
		night = bytes.ReplaceAll(night, []byte("12/9/2026"), []byte(fmt.Sprintf("12/%d/2026", 9+i)))
		raw = append(raw, night...)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	raidAutoQuiet(t, path)
	return raw
}

// The upload-only manifest equals today's scored upload manifest for the same
// log: same night ids, logger, hash and parts. Only the queued input differs:
// today's carries the night files (name, bytes, packs) the manifest is read
// from; upload-only carries the ids, logger and source digest directly.
func TestUploadOnlyManifestEqualsScoredManifest(t *testing.T) {
	for _, tc := range []struct {
		name    string
		loggers []string
	}{
		{"one", []string{"Alia-PvP-EU"}},
		{"largest", []string{"Balia-PvP-EU", "Alia-PvP-EU", "Alia-PvP-EU", "Cora-PvP-EU"}},
		{"no_logger", []string{"Alia-PvP-EU", ""}},
		{"tie_earliest", []string{"Balia-PvP-EU", "Alia-PvP-EU"}},
		{"none_identified", []string{""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			path, first := raidAutoLog(t, game)
			raidLoggerNightsLog(t, path, first, tc.loggers)
			m, _, dir := raidAutoUploads(t, b, true, true)
			html := raidCallHTML(t, b, "raidOpen", path)
			found, notices, err := b.uploadOnlyInput(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range notices {
				if strings.Count(html, n) != 1 {
					t.Errorf("notice %q is not today's", n)
				}
			}
			if m.Status().Pending == 0 {
				if found.Found != nil || len(notices) == 0 {
					t.Fatalf("today queued nothing, upload-only would queue %+v", found.Found)
				}
				return
			}
			_, scored := raidAutoQueued(t, dir)
			if found.Path != scored.Path || len(found.Nights) != 0 || len(found.Boundaries) != len(scored.Boundaries) {
				t.Fatalf("inputs differ beyond the night files: %+v", found)
			}
			a, err := upload.Prepare(context.Background(), t.TempDir(), scored, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			bp, err := upload.Prepare(context.Background(), t.TempDir(), found, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			defer bp.Close()
			if !reflect.DeepEqual(a.Manifest, bp.Manifest) {
				t.Fatalf("manifests differ:\n%+v\n%+v", a.Manifest, bp.Manifest)
			}
		})
	}
}
