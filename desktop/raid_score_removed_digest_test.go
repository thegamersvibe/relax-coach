package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Score on this PC checks the removed log (size, modification time and the
// job's digest) and then scores it. A log that grows after the check must not
// be scored and queued as if it were the checked one: the bytes scored are the
// bytes checked, or the action is refused with RemovedLogChanged and nothing is
// saved for upload.
func TestScoreRemovedLogRefusesLogThatGrewAfterCheck(t *testing.T) {
	scoreRemovedLogGrows(t, &scoreRemovedLogChecked)
}

// The log grows while it is being scored (after the opened file passed the
// check): the second check refuses it before anything is saved or queued.
func TestScoreRemovedLogRefusesLogThatGrewWhileScored(t *testing.T) {
	scoreRemovedLogGrows(t, &raidRemovedScored)
}

func scoreRemovedLogGrows(t *testing.T, hook *func(string)) {
	b, m, f, path, raw := removedLogFixture(t)
	lines := strings.SplitAfter(strings.TrimRight(string(raw), "\n"), "\n")
	extra := lines[len(lines)-1] + "\n"
	*hook = func(p string) {
		if p != path {
			t.Errorf("checked %q, want the removed log %q", p, path)
		}
		file, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Error(err)
			return
		}
		defer file.Close()
		if _, err := file.WriteString(extra); err != nil {
			t.Error(err)
		}
		// Keep it quiet and with a new modification time, as a log
		// appended to and left alone would be.
		later := time.Now().Add(-upload.QuietPeriod - 30*time.Second)
		_ = os.Chtimes(p, later, later)
	}
	defer func() { *hook = func(string) {} }()
	_, err := b.Call("scoreRemovedLog", nil)
	if err == nil || err.Error() != upload.RemovedLogChanged {
		t.Fatalf("a log that grew after the check was scored: err=%v pending=%d", err, m.Status().Pending)
	}
	time.Sleep(50 * time.Millisecond)
	if m.Status().Pending != 0 || raidUploadOnlyCalls(f, "/api/raid-logs/upload") != 0 {
		t.Fatal("a log that grew after the check was queued or sent")
	}
	raidNoSavedNights(t)
}
