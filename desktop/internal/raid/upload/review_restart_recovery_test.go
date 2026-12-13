package upload

import (
	"strings"
	"testing"
	"time"
)

func TestReviewRestartFailedThenUnknown(t *testing.T) {
	f := newSiteTransport(true)
	m, dir := queueOnSite(t, f)
	m.Close()
	failure := &Refusal{Status: 403, Code: "blocked"}
	f.set(true, failure)
	f.reset()
	m, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.retryBase = time.Hour
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Message == failure.Error() })
	f.answer(unknownSite)
	s := recoveryRefresh(t, m, f, time.Now().Add(MeRefreshInterval+time.Second))
	if s.Message != UploadOnlySiteHeld || s.Pending != 1 || strings.Contains(f.seen(), "raw") {
		t.Fatalf("recovered held job: pending=%d message=%q calls=%s", s.Pending, s.Message, f.seen())
	}
}
