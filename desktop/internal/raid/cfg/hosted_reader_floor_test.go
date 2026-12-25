package cfg_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// testdata/hosted-rules/raid-rules-reader/ is a byte-identical copy of the
// site's fixtures/raid-rules-reader/: with-avoidable.json is what the site's
// save stores with an avoidable section, older-reader.json what the site serves
// for that same revision to a reader that does not declare the section (and
// what a save without the section stores). The site's tests pin the other side.
func readerFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "hosted-rules", "raid-rules-reader", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The app at the floor reads the full revision, the officers' choices
// applied; the copy served to an older reader is the same rules with the
// built-in avoidable policy, so both readers agree on everything else.
func TestHostedReaderFloorParityWithSite(t *testing.T) {
	t.Parallel()
	full := hostedConfig(t, readerFixture(t, "with-avoidable.json"))
	older := hostedConfig(t, readerFixture(t, "older-reader.json"))
	if full.RulesSource() != older.RulesSource() || full.ConfigVersion() != older.ConfigVersion() {
		t.Fatalf("revision: %+v vs %+v", full.RulesSource(), older.RulesSource())
	}
	if !reflect.DeepEqual(full.PrepRules, older.PrepRules) || !reflect.DeepEqual(full.Scoring, older.Scoring) {
		t.Fatal("the two copies disagree beyond the avoidable section")
	}
	if full.HostedAvoidableDropped() != nil || older.HostedAvoidableDropped() != nil {
		t.Fatalf("dropped %+v / %+v", full.HostedAvoidableDropped(), older.HostedAvoidableDropped())
	}
	for _, tc := range []struct {
		encounter, spell int64
		weight           float64
		note             string
	}{
		{3345, 1328846, 0.5, "weight 0.5 set by officers"},
		{3337, 1250494, 0, "turned off by officers"},
		{3338, 1, 0, "turned off by officers (progress boss)"},
		{3345, 1263738, 1, ""},
	} {
		if w, n := full.AvoidableAdjustment(tc.encounter, tc.spell); w != tc.weight || n != tc.note {
			t.Fatalf("floor reader %d/%d: %v %q", tc.encounter, tc.spell, w, n)
		}
		if w, n := older.AvoidableAdjustment(tc.encounter, tc.spell); w != 1 || n != "" {
			t.Fatalf("older-reader copy %d/%d: %v %q", tc.encounter, tc.spell, w, n)
		}
	}
	doc, err := cfg.ReadHostedRules(readerFixture(t, "older-reader.json"))
	if err != nil || doc.Avoidable != nil {
		t.Fatalf("older-reader copy carries a section: %v", err)
	}
}
