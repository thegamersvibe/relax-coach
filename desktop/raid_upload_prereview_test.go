package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Pre-review findings (1.9.8) through the real bridge and HTTP client.

// The site answers off while the real client is sending the upload-only raw
// log: the transfer is stopped, the job is removed with the notice and the
// Score on this PC log, and nothing is lost silently.
func TestUploadOnlyHTTPSwitchOffDuringRaw(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	m, f, _ := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlySite(f, "officer", true)
	f.holdPath = "/storage/raw/"
	if _, err := raidUploadOnlyCall(b, path); err != nil {
		t.Fatal(err)
	}
	m.Start()
	select {
	case <-f.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("raw PUT did not start")
	}
	raidUploadOnlySite(f, "officer", false)
	if _, err := m.Officer(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(f.release)
	raidAutoWait(t, func() bool { s := m.Status(); return !s.Busy && s.Pending == 0 })
	s := m.Status()
	if s.PackMessage != upload.UploadOnlySiteOffRemoved || s.RemovedLog == "" {
		t.Fatalf("switch off during the HTTP transfer: %+v", s)
	}
}

func removedLogFixture(t *testing.T) (*nativeBridge, *upload.Manager, *raidUploadServer, string, []byte) {
	t.Helper()
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	m, f, _ := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlySite(f, "officer", true)
	if _, err := raidUploadOnlyCall(b, path); err != nil {
		t.Fatal(err)
	}
	raidUploadOnlySite(f, "officer", false)
	m.Start()
	raidAutoWait(t, func() bool { s := m.Status(); return !s.Busy && s.Pending == 0 && s.RemovedLog != "" })
	return b, m, f, path, raw
}

// A different file at the removed job's path is refused, not scored and queued.
func TestScoreRemovedLogRefusesChangedFile(t *testing.T) {
	b, m, f, path, raw := removedLogFixture(t)
	replacement := raidBossBoundaryLog(t, true, true, false, 0)
	if bytes.Equal(raw, replacement) {
		t.Fatal("replacement equals the original")
	}
	if err := os.WriteFile(path, replacement, 0600); err != nil {
		t.Fatal(err)
	}
	raidAutoQuiet(t, path)
	_, err := b.Call("scoreRemovedLog", nil)
	if err == nil || err.Error() != "The log file changed since upload; open it again." {
		t.Fatalf("changed file: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if m.Status().Pending != 0 || raidUploadOnlyCalls(f, "/api/raid-logs/upload") != 0 {
		t.Fatal("changed file was queued or sent")
	}
}

// A missing file fails without an upload (pin).
func TestScoreRemovedLogMissingFile(t *testing.T) {
	b, m, f, path, _ := removedLogFixture(t)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	v, err := b.Call("scoreRemovedLog", nil)
	failed := err != nil
	if page, ok := v.(string); ok {
		failed = failed || strings.Contains(page, "data-raid-failed")
	}
	if !failed || m.Status().Pending != 0 || raidUploadOnlyCalls(f, "/api/raid-logs/upload") != 0 {
		t.Fatal("missing file must fail without an upload")
	}
}

// Idle with an empty queue, Retry re-reads /me so Upload log appears once the
// site turns its switch on.
func TestIdleRetryRefreshesSiteSwitch(t *testing.T) {
	_, _, b := raidOpeningFixture(t)
	m, f, _ := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlySite(f, "officer", false)
	m.Start()
	raidAutoWait(t, func() bool { s := m.Status(); return !s.Busy && s.Role == "officer" })
	raidUploadOnlySite(f, "officer", true)
	if _, err := b.Call("retryRaidUpload", nil); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !m.ServerScoring() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !m.ServerScoring() {
		t.Fatal("Retry with an empty queue did not re-read /me")
	}
}
