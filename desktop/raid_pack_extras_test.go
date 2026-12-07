package main

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

// raidExtrasAtStart is what the app's own start-up registered, read in
// TestMain before any test runs. resetRaidBrowseExtras registers the lanes
// again, so a test that ran after another test's reset could not tell whether
// start-up had registered anything; this copy can.
var raidExtrasAtStart []string

func TestMain(m *testing.M) {
	raidExtrasAtStart = raidBrowseExtras.Kinds()
	os.Exit(m.Run())
}

// requireReleaseExtrasAtStart fails unless start-up registered exactly gear,
// positions and auras (so not events).
func requireReleaseExtrasAtStart(t *testing.T) {
	t.Helper()
	if want := []string{"auras", "gear", "positions"}; !slices.Equal(raidExtrasAtStart, want) {
		t.Fatalf("the app registered %v at start, want %v", raidExtrasAtStart, want)
	}
}

// resetRaidBrowseExtras puts the production registry back to what the app
// registers at start. A test that registers another lane defers it.
func resetRaidBrowseExtras() {
	raidBrowseExtras = browse.Registry{}
	registerRaidBrowseExtras()
}

// What the release registers at start: gear, positions and auras, and not the
// events lane. The registry as it is now must say the same, so no earlier
// test left another lane behind.
func TestRaidReleaseRegistersGearPositionsAurasNotEvents(t *testing.T) {
	requireReleaseExtrasAtStart(t)
	if now := raidBrowseExtras.Kinds(); !slices.Equal(now, raidExtrasAtStart) {
		t.Fatalf("the registry holds %v, the app registered %v", now, raidExtrasAtStart)
	}
}

// The auras lane is built from the embedded lists (raidrules.Auras), not from
// an empty writer: registration asks raidAuras once and registers what it
// returns, so a pack built afterwards differs from the shipped lists' pack
// exactly when the lists differ.
func TestRaidReleaseAurasComeFromRaidRules(t *testing.T) {
	if reflect.ValueOf(raidAuras).Pointer() != reflect.ValueOf(raidrules.Auras).Pointer() {
		t.Fatal("raidAuras is not raidrules.Auras")
	}
	shipped := raidAurasDigests(t)
	configured, err := browse.NewAuras(browse.AuraConfig{
		Consumables: []browse.AuraSpell{{SpellID: 9001, Name: "Synthetic Flask", Category: "flask", Evidence: "Synthetic", Ticked: true}},
		RaidBuffs:   []browse.AuraSpell{{SpellID: 9002, Name: "Synthetic Blessing", Category: "world", Evidence: "Synthetic", Ticked: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	raidAuras = func() (browse.Auras, error) { calls++; return configured, nil }
	t.Cleanup(func() { raidAuras = raidrules.Auras; resetRaidBrowseExtras() })
	resetRaidBrowseExtras()
	if calls != 1 {
		t.Fatalf("registration asked raidAuras %d times, want 1", calls)
	}
	if got := raidAurasDigests(t); slices.Equal(got, shipped) || len(got) != len(shipped) {
		t.Fatalf("the registered auras writer is not the one raidAuras returned: %d and %d objects, equal=%v", len(got), len(shipped), slices.Equal(got, shipped))
	}
}

// raidAurasDigests builds a small night's packs through the officer page path
// and returns the format-2 manifest's auras digests in order.
func raidAurasDigests(t *testing.T) []string {
	t.Helper()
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
	if err != nil || len(pages) != 1 || len(pages[0].BrowsePacks) != 2 {
		t.Fatalf("pages=%d err=%v", len(pages), err)
	}
	var manifest struct {
		Extras []struct {
			Kind   string `json:"kind"`
			SHA256 string `json:"sha256"`
		} `json:"extras"`
	}
	if err := json.Unmarshal(pages[0].BrowsePacks[1].Manifest, &manifest); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range manifest.Extras {
		if x.Kind == "auras" {
			if x.SHA256 == "" {
				t.Fatal("auras extra without a digest")
			}
			out = append(out, x.SHA256)
		}
	}
	if len(out) == 0 {
		t.Fatal("pack has no auras extra")
	}
	return out
}

// The officer page path (readRaidPagesSelected with packs on, as the app calls
// it) with nothing registered by the test: the format-2 pack carries gear,
// positions and auras and no other kind, and the format-1 pack carries none.
func TestRaidReleasePacksCarryGearPositionsAuras(t *testing.T) {
	requireReleaseExtrasAtStart(t)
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
