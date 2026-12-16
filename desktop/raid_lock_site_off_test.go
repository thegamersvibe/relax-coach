package main

import (
	"context"
	"testing"
	"time"
)

// raidSiteKick runs the report's background site ask (kickSiteOfficerLocked)
// once, past its raidSiteAskEvery throttle, and waits for it to finish.
// It reports whether the kick decided to ask (the in-game reading refused a
// save the site path could open and no fresh officer answer was held).
func raidSiteKick(t *testing.T, b *nativeBridge) bool {
	t.Helper()
	raidSiteKickIdle(t, b) // an earlier report's ask would skip this one
	b.mu.Lock()
	b.siteAskedAt = time.Time{}
	b.mu.Unlock()
	_ = accountProjection(t, b)
	raidSiteKickIdle(t, b)
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.siteAskedAt.IsZero()
}

func raidSiteKickIdle(t *testing.T, b *nativeBridge) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		b.mu.Lock()
		asking := b.siteAsking
		b.mu.Unlock()
		if !asking {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("background site ask never finished")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Uploads Off sends no identity request (docs/raid/UPLOAD.md): with a linked
// site officer and an in-game member, neither a Raids action (askSiteOfficer)
// nor the report's background ask (kickSiteOfficerLocked) reaches /me, and
// Raids stays closed on the in-game rule. Officer itself reports
// not-officer with the Off error.
func TestRaidLockSiteOffSendsNoMe(t *testing.T) {
	// Each path on its own fixture: an officer answer one path got would
	// keep the other from asking.
	for _, tc := range []struct {
		name  string
		drive func(t *testing.T, b *nativeBridge)
	}{
		{"action", func(t *testing.T, b *nativeBridge) {
			if _, err := b.raidPage(); err == nil {
				t.Error("uploads off: the Raids page opened from the site")
			}
			raidSiteKickIdle(t, b)
		}},
		{"kick", func(t *testing.T, b *nativeBridge) {
			if !raidSiteKick(t, b) {
				t.Fatal("fixture: the background site ask did not run")
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			raidRankSave(t, game, "A#1", raidMemberSave())
			s := raidSiteSetupOff(t, b, "officer")
			tc.drive(t, b)
			if n := raidSiteMeCalls(s); n != 0 {
				t.Errorf("uploads off: the %s path made %d /me calls, want 0", tc.name, n)
			}
			if page, tab := raidSiteOpen(t, b); page || tab {
				t.Errorf("uploads off: page %v tab %v, want closed", page, tab)
			}
			raidSiteKickIdle(t, b)
			ok, err := s.m.Officer(context.Background())
			if ok || err == nil || err.Error() != "Uploads are off in Settings." {
				t.Errorf("Officer while off = %v, %v; want false, Uploads are off in Settings.", ok, err)
			}
			if n := raidSiteMeCalls(s); n != 0 {
				t.Errorf("uploads off made %d /me calls in all, want 0", n)
			}
		})
	}
}

// Turning uploads Off closes Raids at once although a fresh site officer
// answer is held: Off never grants from a held answer and asks nothing. On
// again, the site path works as before. The On phase is the control: it
// does send /me.
func TestRaidLockSiteOffDropsHeldOfficer(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	raidRankSave(t, game, "A#1", raidMemberSave())
	s := raidSiteSetup(t, b, "officer")
	if page, tab := raidSiteOpen(t, b); !page || !tab {
		t.Fatalf("uploads on, site officer: page %v tab %v, want open", page, tab)
	}
	on := raidSiteMeCalls(s)
	if on == 0 {
		t.Fatal("uploads on: the site officer opened Raids without a /me")
	}
	if err := s.m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if page, tab := raidSiteOpen(t, b); page || tab {
		t.Fatalf("uploads off with a held officer answer: page %v tab %v, want closed", page, tab)
	}
	raidSiteKick(t, b)
	if n := raidSiteMeCalls(s); n != on {
		t.Fatalf("uploads off made %d more /me calls, want 0", n-on)
	}
	if err := s.m.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if page, tab := raidSiteOpen(t, b); !page || !tab {
		t.Fatalf("uploads on again: page %v tab %v, want open", page, tab)
	}
}
