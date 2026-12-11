package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A listed instance the log once showed with difficulty 0 is still that
// instance: after a new header and a zone-in with a difficulty, a boss pull
// alone brings the group back within the gap, as without that line. Review
// repro: map 2981 seen at difficulty 0, a header, the zone-in at 242, boss
// 3337, a legacy graveyard exit, then boss 3338 with no zone line.
func TestListedMapSeenOpenRejoinedByEncounter(t *testing.T) {
	for _, seen := range []bool{false, true} {
		t.Run(map[bool]string{false: "never-seen-open", true: "seen-open-before-header"}[seen], func(t *testing.T) {
			var es []model.Event
			if seen {
				es = append(es, headerAt(0, headerRaw), outdoorZone(1, 43, 0))
			}
			h := int64(10000)
			first := instanceBoss(7, h+1000, 43, 20)
			out := first[len(first)-1].TimeMs + 100
			second := instanceBoss(8, out+30000, 43, 20)
			es = append(es, headerAt(h, headerRaw), raidZone(h+1))
			es = append(es, first...)
			es = append(es, outdoorZone(out, 0, 0))
			es = append(es, second...)
			r := only(t, build(t, es, params()))
			if r.InstanceID != 43 || len(r.Fights) != 2 || r.Fights[1].EncounterID != 8 || r.EndMs != second[len(second)-1].TimeMs {
				t.Fatalf("instance=%d fights=%d end=%d", r.InstanceID, len(r.Fights), r.EndMs)
			}
		})
	}
}
