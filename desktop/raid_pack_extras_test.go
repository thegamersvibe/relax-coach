package main

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
)

// resetRaidBrowseExtras puts the production registry back to what the app
// registers at start. A test that registers another lane defers it.
func resetRaidBrowseExtras() {
	raidBrowseExtras = browse.Registry{}
	registerRaidBrowseExtras()
}

// What the release registers, read from the production registry itself: gear,
// positions and auras are taken (a second registration is refused), and the
// events lane is free (it registers), so it was not registered.
func TestRaidReleaseRegistersGearPositionsAurasNotEvents(t *testing.T) {
	t.Cleanup(resetRaidBrowseExtras)
	for _, x := range []browse.Extra{browse.GearExtra{}, browse.Positions{}, browse.Auras{}} {
		if err := raidBrowseExtras.Register(x); err == nil {
			t.Fatalf("%s is not registered in production", x.Kind())
		}
	}
	if err := raidBrowseExtras.Register(browse.Events{}); err != nil {
		t.Fatalf("the events lane is registered in production: %v", err)
	}
}

// The officer page path (readRaidPagesSelected with packs on, as the app calls
// it) with nothing registered by the test: the format-2 pack carries gear,
// positions and auras and no other kind, and the format-1 pack carries none.
func TestRaidReleasePacksCarryGearPositionsAuras(t *testing.T) {
	path, _ := syntheticNightFile(t, 6<<20, 60, 0)
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	pages, err := readRaidPagesSelected(f, nil, c, "", -1, true)
	if err != nil || len(pages) != 1 {
		t.Fatalf("pages=%d err=%v", len(pages), err)
	}
	kinds := raidPackExtraKinds(t, pages[0])
	if len(kinds) != 3 {
		t.Fatalf("format-2 extras: want gear, positions and auras only, got %v", kinds)
	}
	var first struct {
		FormatVersion int               `json:"formatVersion"`
		Extras        []json.RawMessage `json:"extras"`
	}
	if err := json.Unmarshal(pages[0].BrowsePacks[0].Manifest, &first); err != nil || first.FormatVersion != 1 || len(first.Extras) != 0 {
		t.Fatalf("format-1 pack: version=%d extras=%d err=%v", first.FormatVersion, len(first.Extras), err)
	}
}

// raidPackExtraKinds requires both browse packs and returns the format-2
// manifest's extra objects per kind; every registered kind must be present,
// so the read really ran each writer over the night.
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
