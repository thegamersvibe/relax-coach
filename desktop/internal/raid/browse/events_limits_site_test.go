package browse

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

// The events writer has no schema.json mirror (siteExtraProjections skips
// eventsLimits): it reads its caps from limits.json. This pins each field of
// the site's eventsLimits count projection in the snapshot to the limits.json
// value the writer applies, so the two cannot drift. A new site field fails
// until it is mapped here.
func TestEventsLimitsMatchSiteSnapshot(t *testing.T) {
	writer := map[string]int{
		"bossDeaths":    limits.EventBossDeaths, // eventBossDeaths
		"fightBytes":    limits.EventFightBytes, // eventFightBytes (gzip per fight)
		"fightRows":     limits.EventFightRows,  // eventFightRows
		"missTypes":     limits.EventMissTypes,  // eventMissTypes
		"partBytes":     limits.SliceBytes,      // sliceBytes: the seam's per-part gzip limit
		"partJSONBytes": limits.ExtraJSONBytes,  // extraJSONBytes: the seam's per-part JSON limit
		"partRows":      limits.EventPartRows,   // eventPartRows
		"parts":         limits.EventFightParts, // eventFightParts
		"spells":        limits.EventSpells,     // eventSpells
		"units":         limits.EventUnits,      // eventUnits
	}
	rules := readSiteSnapshot(t).Rules
	root, ok := rules["eventsLimits"]
	if !ok || root.Kind != "object" {
		t.Fatal("site snapshot lacks the eventsLimits object")
	}
	if fields := slices.Sorted(maps.Keys(writer)); !reflect.DeepEqual(root.Fields, fields) {
		t.Fatalf("eventsLimits fields: site %q, limits.json mapping %q", root.Fields, fields)
	}
	for _, key := range root.Fields {
		r := rules["eventsLimits."+key]
		if r.Kind != "integer" || r.Max == nil {
			t.Errorf("eventsLimits.%s: want a bounded integer, got kind %q", key, r.Kind)
			continue
		}
		if want := writer[key]; *r.Max != int64(want) {
			t.Errorf("eventsLimits.%s: site max %d, limits.json %d", key, *r.Max, want)
		}
	}
}
