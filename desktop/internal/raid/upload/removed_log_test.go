package upload

import (
	"os"
	"testing"
)

// The site answers off and the queued upload-only job is removed: the local
// combat log stays on disk, and the status carries its path so Settings and
// the Raids page can offer "Score on this PC" for that log. Taking the path
// (the button's one use) clears it.
func TestUploadOnlySiteOffRemovalKeepsLogPath(t *testing.T) {
	f := newSiteTransport(true)
	m, dir := queueOnSite(t, f)
	defer m.Close()
	in := queuedJobs(t, dir).Jobs[0].Input
	f.set(false, nil)
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && s.PackMessage == UploadOnlySiteOffRemoved })
	if s.RemovedLog != in.Path || in.Path == "" {
		t.Fatalf("removed job's log path %q, want %q", s.RemovedLog, in.Path)
	}
	if _, err := os.Stat(in.Path); err != nil {
		t.Fatalf("local log not kept: %v", err)
	}
	if got, err := m.TakeRemovedLog(); err != nil || got != in.Path {
		t.Fatalf("TakeRemovedLog %q, want %q", got, in.Path)
	}
	if s := m.Status(); s.RemovedLog != "" || s.PackMessage != UploadOnlySiteOffRemoved {
		t.Fatalf("after use: %+v", s)
	}
	if got, err := m.TakeRemovedLog(); err != nil || got != "" {
		t.Fatalf("second take %q", got)
	}
	if _, err := os.Stat(in.Path); err != nil {
		t.Fatalf("local log not kept: %v", err)
	}
}

// A build with the switch off removes a queued upload-only job at load: the
// local log stays and its path rides in the status with the notice.
func TestServerScoringOffRemovalKeepsLogPath(t *testing.T) {
	f := &testTransport{linked: true}
	dir := foundQueue(t, f)
	in := queuedJobs(t, dir).Jobs[0].Input
	m, err := newManager(dir, f, false)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if s := m.Status(); s.PackMessage != UploadOnlyRemoved || s.RemovedLog != in.Path || in.Path == "" {
		t.Fatalf("status %+v, want path %q", s, in.Path)
	}
	if _, err := os.Stat(in.Path); err != nil {
		t.Fatalf("local log not kept: %v", err)
	}
}

// The path is session state beside the saved notice: another notice replacing
// it hides the path, and a restart keeps the notice but not the path.
func TestRemovedLogFollowsItsNotice(t *testing.T) {
	f := newSiteTransport(true)
	m, dir := queueOnSite(t, f)
	f.set(false, nil)
	m.Start()
	waitStatus(t, m, func(s Status) bool { return s.RemovedLog != "" })
	m.Close()
	again, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if s := again.Status(); s.PackMessage != UploadOnlySiteOffRemoved || s.RemovedLog != "" {
		t.Fatalf("after restart: %+v", s)
	}
	f2 := &testTransport{linked: true}
	other, err := newManager(foundQueue(t, f2), f2, false)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.packNotice("Browse pack not uploaded: synthetic.")
	if s := other.Status(); s.RemovedLog != "" || takeRemovedPath(other) != "" {
		t.Fatalf("path outlived its notice: %+v", s)
	}
}

// takeRemovedPath is TakeRemovedLog's path; a refusal counts as no path.
func takeRemovedPath(m *Manager) string {
	path, _ := m.TakeRemovedLog()
	return path
}
