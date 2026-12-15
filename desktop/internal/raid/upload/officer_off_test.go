package upload

import (
	"context"
	"strings"
	"testing"
	"time"
)

func siteMeCount(tr *siteOfficerTransport) int {
	n := 0
	for _, c := range strings.Split(tr.seen(), ",") {
		if c == "me" {
			n++
		}
	}
	return n
}

// Officer is the one /me outside the upload worker: while uploads are Off it
// sends nothing and answers not-officer with errUploadsOff, and SiteOfficerNow
// does not grant from an officer answer held from before Off. On again, both
// behave as before.
func TestOfficerOffSendsNoMeAndNeverGrants(t *testing.T) {
	m, tr, _ := siteOfficerManager(t)
	tr.answer(siteOfficerID, nil)
	if ok, err := m.Officer(context.Background()); !ok || err != nil {
		t.Fatalf("on: Officer = %v, %v; want true, nil", ok, err)
	}
	if !m.SiteOfficerNow(2 * time.Minute) {
		t.Fatal("on: a fresh officer answer did not grant")
	}
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if m.SiteOfficerNow(2 * time.Minute) {
		t.Fatal("off: the held officer answer granted")
	}
	ok, err := m.Officer(context.Background())
	if ok || err == nil || err.Error() != "Uploads are off in Settings." {
		t.Fatalf("off: Officer = %v, %v; want false, Uploads are off in Settings.", ok, err)
	}
	if n := siteMeCount(tr); n != 1 {
		t.Fatalf("/me calls = %d, want 1 (none while off)", n)
	}
	if err := m.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if ok, err := m.Officer(context.Background()); !ok || err != nil {
		t.Fatalf("on again: Officer = %v, %v; want true, nil", ok, err)
	}
	if n := siteMeCount(tr); n != 2 {
		t.Fatalf("/me calls = %d, want 2", n)
	}
	if !m.SiteOfficerNow(2 * time.Minute) {
		t.Fatal("on again: a fresh officer answer did not grant")
	}
}
