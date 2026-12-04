package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The same raw keeps its in-flight transfer, but its latest scored night must
// still be sent after the held transfer completes. A stable ID alone is not proof.
func TestRaidAutoUploadRescoreResumesSameRaw(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	m, f, dir := raidAutoUploads(t, b, true, true)
	f.holdPath = "/storage/raw/"
	raidCallHTML(t, b, "raidOpen", path)
	before, _ := raidAutoQueued(t, dir)
	m.Start()
	raidAutoWait(t, func() bool {
		select {
		case <-f.entered:
			return true
		default:
			return false
		}
	})
	b.raidRules.Scoring.Version += "-rescore"
	raidCallHTML(t, b, "raidPage")
	after, in := raidAutoQueued(t, dir)
	if after != before || len(in.Nights) != 1 || m.Status().Pending != 1 {
		t.Fatal("same raw replaced or lost the in-flight job")
	}
	written, err := os.ReadFile(filepath.Join(filepath.Dir(configPath()), "raids", in.Nights[0].Name))
	if err != nil || !bytes.Equal(written, in.Nights[0].Bytes) {
		t.Fatal("latest night is not the written night", err)
	}
	close(f.release)
	raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy })
	f.mu.Lock()
	defer f.mu.Unlock()
	counts := map[string]int{}
	for _, call := range f.calls {
		counts[call]++
	}
	if len(f.abandoned) != 0 || !f.complete[raidUploadHash(raw)] || counts["POST /api/raid-logs/upload/start"] != 1 || counts["PUT /storage/raw/"+raidUploadHash(raw)] != 1 {
		t.Fatal("same raw was cancelled, abandoned or restarted", f.calls)
	}
	if len(f.nights) != 2 || bytes.Equal(f.nights[0], written) || !bytes.Equal(f.nights[1], written) {
		t.Fatal("held completion discarded the newest scored night")
	}
	if source, err := os.ReadFile(path); err != nil || !bytes.Equal(source, raw) {
		t.Fatal("raw source changed", err)
	}
}
