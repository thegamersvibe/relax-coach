package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

// A change during the picker's FIRST site ask (App.mu released, before the
// picker opens) is stale too: the picker's result must not go to the account
// or night that replaced the one the user started from.
func TestRaidPickerStaleAfterFirstSiteAsk(t *testing.T) {
	nightOpened := func(t *testing.T, a *App, b *nativeBridge) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.raidSelection = &raidSelection{Game: a.game, Account: a.account, Path: a.raidSelection.Path, Night: 1}
		a.raidRevision++
	}
	for _, tc := range []struct {
		name, kind string
		change     func(t *testing.T, a *App, b *nativeBridge)
	}{
		{"log/night", "log", nightOpened},
		{"log/account", "log", raidSwitchToB},
		{"officer/night", "officer", nightOpened},
		{"officer/account", "officer", raidSwitchToB},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game, a, b := raidOpeningFixture(t)
			raidRankSave(t, game, "A#1", raidMemberSave())
			accountSave(t, game, "B#2", "Beta")
			raidRankSave(t, game, "B#2", officerSave())
			log := filepath.Join(game, "Logs", "WoWCombatLog-fixture.txt")
			raidOpeningLog(t, log, 99)
			raidSiteSetup(t, b, "officer")
			a.mu.Lock()
			a.raidSelection = &raidSelection{Game: a.game, Account: "A#1", Path: log}
			a.mu.Unlock()
			picks := 0
			b.services.chooseFile = func(_ context.Context, kind string) (string, error) {
				picks++
				if kind == "log" {
					return log, nil
				}
				return filepath.Join(game, "officer-fixture.txt"), nil
			}
			changed := false
			var sel *raidSelection
			raidSiteAsked = func() {
				if !changed {
					changed = true
					tc.change(t, a, b)
					a.mu.Lock()
					sel = a.raidSelection // as the change left it
					a.mu.Unlock()
				}
			}
			t.Cleanup(func() { raidSiteAsked = func() {} })
			_, err := b.chooseRaidFile(tc.kind)
			if !changed {
				t.Fatal("fixture: the site was not asked with App.mu released")
			}
			if !errors.Is(err, errRaidPickerStale) {
				t.Fatalf("change during the first site ask: err %v, want stale", err)
			}
			if picks != 0 {
				t.Fatalf("picker opened %d times for a stale start", picks)
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.raidSelection != sel {
				t.Fatal("a stale picker changed the selection after the change")
			}
		})
	}
}
