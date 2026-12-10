package raidworker

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// S-C.2 restart semantics the fake site can model (مانع A3 B1). The frozen
// contract lets the site either delete the pending row or leave it in a
// state the same worker's next start admits; the S-C lane settles which.
const (
	// restartDelete (a): restart deletes the worker's own pending pack row.
	restartDelete = "delete"
	// restartReadmit (b): restart marks the row abandoned (deleted_at) and
	// the same worker's next start re-admits it as a first start.
	restartReadmit = "readmit"
	// restartBlock (c): today's SQL as frozen: the row is marked abandoned
	// and keeps its primary key (0026:66), and start refuses any existing
	// row with deleted_at not null (0028:397-398 upload_conflict).
	restartBlock = "block"
)

// D1 under each restart semantics: (a) and (b) publish in the same run;
// (c) degrades safely: the entry is retired publication_stale with no
// failure backoff, and later runs neither restart again nor loop.
func TestRestartThenStartUnderEachSiteSemantics(t *testing.T) {
	for _, mode := range []string{restartDelete, restartReadmit, restartBlock} {
		t.Run(mode, func(t *testing.T) {
			// Run 1 (another build): its start reaches the site and the reply
			// is lost; the site keeps a pending merged row with that pack.
			f, c := identitySite(t, fixtureConfig(t))
			f.score = &fakeScore{calls: map[string]int{}, restartSupported: true, restartMode: mode}
			f.failAt = "start"
			if _, e := Run(context.Background(), c, io.Discard); e == nil {
				t.Fatal("run 1 did not stop at start")
			}
			entries := readJournal(t, c)
			for h, p := range entries {
				p.Engine = "raid-worker-old"
				entries[h] = p
			}
			b, _ := json.Marshal(entries)
			if len(entries) != 1 || os.WriteFile(filepath.Join(c.StateDir, "pending.json"), b, 0600) != nil {
				t.Fatalf("journal %v", entries)
			}
			f.reservedPack = []byte(`{"formatVersion":2,"revision":"old"}`)
			s, e := Run(context.Background(), c, io.Discard)
			left := readJournal(t, c)
			if mode != restartBlock {
				if e != nil || f.restarts != 1 || s.Restarted != 1 || s.Merged != 1 || f.finishes != 1 || len(left) != 0 {
					t.Fatalf("not published: %v restarts=%d %+v pending=%v", e, f.restarts, s, left)
				}
				return
			}
			if f.restarts != 1 || s.Merged != 0 || len(left) != 0 || len(s.Retired) != 1 || s.Retired[0].Reason != "publication_stale" {
				t.Fatalf("abandoned row: %v restarts=%d %+v pending=%v", e, f.restarts, s, left)
			}
			for _, failure := range s.Failures {
				if failure.NightID == f.night {
					t.Fatalf("a stale publication recorded backoff: %+v", failure)
				}
			}
			// Later runs: the night comes back through waiting and meets the
			// abandoned row (one conflict, then backoff); never another
			// restart, never a start per run forever.
			conflicts := f.abandonedConflicts
			for run := 2; run <= 4; run++ {
				if _, e := Run(context.Background(), c, io.Discard); e == ErrAuth || e == ErrLocal {
					t.Fatal(e)
				}
			}
			if f.restarts != 1 || f.abandonedConflicts-conflicts > 1 {
				t.Fatalf("looped: restarts=%d conflicts %d -> %d", f.restarts, conflicts, f.abandonedConflicts)
			}
		})
	}
}

// D1 hole (مانع A3): a rebuild from waiting (here: resume's finish was busy,
// so the night came back through waiting) must not overwrite the pending
// entry's engine/config before its start conflicts with the old reservation.
// Otherwise the next resume sees "same build", never restarts, and every
// start answers upload_conflict until retention.
func TestWaitingRebuildKeepsPendingIdentity(t *testing.T) {
	f, c := identitySite(t, fixtureConfig(t))
	f.score = &fakeScore{calls: map[string]int{}, restartSupported: true}
	f.failAt = "start" // run 1: the start reaches the site, its reply is lost
	if _, e := Run(context.Background(), c, io.Discard); e == nil {
		t.Fatal("run 1 did not stop at start")
	}
	entries := readJournal(t, c)
	var hash string
	for h, p := range entries {
		hash, p.Engine = h, "raid-worker-old"
		entries[h] = p
	}
	b, _ := json.Marshal(entries)
	if len(entries) != 1 || os.WriteFile(filepath.Join(c.StateDir, "pending.json"), b, 0600) != nil {
		t.Fatalf("journal %v", entries)
	}
	f.reservedPack = []byte(`{"formatVersion":2,"revision":"old"}`)
	// Run 2: finish is busy; waiting rebuilds the night and its start meets
	// the old reservation.
	// (run 1's backoff has run out.)
	f.finishBusy = 1
	if e := os.Remove(filepath.Join(c.StateDir, "failures.json")); e != nil && !os.IsNotExist(e) {
		t.Fatal(e)
	}
	before := f.startCalls
	_, _ = Run(context.Background(), c, io.Discard)
	if f.startCalls == before {
		t.Fatal("run 2 did not rebuild through waiting")
	}
	if f.restarts != 0 {
		t.Fatalf("run 2 restarted without a resume: %d", f.restarts)
	}
	if p, ok := readJournal(t, c)[hash]; !ok || p.Engine != "raid-worker-old" {
		t.Fatalf("waiting overwrote the pending identity: %+v", p)
	}
	// Run 3 (the backoff has run out): resume restarts and publishes.
	if e := os.Remove(filepath.Join(c.StateDir, "failures.json")); e != nil && !os.IsNotExist(e) {
		t.Fatal(e)
	}
	s, e := Run(context.Background(), c, io.Discard)
	if e != nil || f.restarts != 1 || s.Merged != 1 || len(readJournal(t, c)) != 0 {
		t.Fatalf("run 3: %v restarts=%d %+v", e, f.restarts, s)
	}
}
