package main

import (
	"encoding/json"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
)

// registerAllRaidBrowseExtras registers the three pack extras the release
// registers (gear, positions, auras) on the production registry for one test.
// Production keeps the registry empty until the release PR registers them.
func registerAllRaidBrowseExtras(t *testing.T) {
	t.Helper()
	raidBrowseExtras = browse.Registry{}
	t.Cleanup(func() { raidBrowseExtras = browse.Registry{} })
	for _, x := range []browse.Extra{browse.GearExtra{}, browse.Positions{}, browse.Auras{}} {
		if err := raidBrowseExtras.Register(x); err != nil {
			t.Fatal(err)
		}
	}
}

// raidPackExtraKinds requires both browse packs and returns the format-2
// manifest's extra objects per kind; every registered kind must be present,
// so the memory read really ran each writer over the night.
func raidPackExtraKinds(t *testing.T, p raidPageModel) map[string]int {
	t.Helper()
	if p.BrowseError != "" || len(p.BrowsePacks) != 2 {
		t.Fatalf("browse packs not built: packs=%d error=%q", len(p.BrowsePacks), p.BrowseError)
	}
	var manifest struct {
		FormatVersion int `json:"formatVersion"`
		Extras        []struct {
			Kind string `json:"kind"`
		} `json:"extras"`
	}
	if err := json.Unmarshal(p.BrowsePacks[1].Manifest, &manifest); err != nil || manifest.FormatVersion != 2 {
		t.Fatalf("format-2 manifest unreadable: version=%d err=%v", manifest.FormatVersion, err)
	}
	kinds := map[string]int{}
	for _, x := range manifest.Extras {
		kinds[x.Kind]++
	}
	for _, kind := range []string{"auras", "gear", "positions"} {
		if kinds[kind] == 0 {
			t.Fatalf("pack has no %s extra: %v", kind, kinds)
		}
	}
	return kinds
}
