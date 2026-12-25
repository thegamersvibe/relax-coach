package raidworker

// Synthetic logs only: no real log data or identities.

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Bosses of a listed dungeon in an open-world run admit no raid: two
// Shadowfang Keep (33) bosses with three players, then six group members on
// trash, is no raid night and no worker analysis, as before the dungeons
// were listed. Control: zoned into 33, the same pulls are the dungeon night.
func TestListedDungeonBossesAdmitNoInferredRaid(t *testing.T) {
	c := rules(t)
	six := tenPlayers()[:6]
	for _, opening := range []int64{1, 33} {
		t.Run(fmt.Sprintf("opening-zone-%d", opening), func(t *testing.T) {
			l := newClockLog(t)
			l.header(0)
			if opening == 33 {
				l.zone(1, 33, "Shadowfang Keep", 1)
			} else {
				l.zone(1, 1, "Kalimdor", 0)
			}
			l.actorsPull(30000, 700001, 33, 1, 3, six[:3])
			l.actorsPull(130000, 700002, 33, 1, 3, six[:3])
			l.actorsTrash(230000, six)
			raw := l.b.Bytes()
			out := readListing(t, raw, c)
			for i, k := range out.kinds {
				if k == model.RunRaid {
					t.Fatalf("night %d is a raid (status %v)", i, out.nights[i].Status)
				}
			}
			if runs := analyses(t, raw, c); len(runs) != 0 {
				t.Fatalf("worker analyses=%d want 0", len(runs))
			}
			if opening == 33 && (len(out.kinds) != 1 || out.kinds[0] != model.RunDungeon) {
				t.Fatalf("zone 33: kinds=%v want one dungeon", out.kinds)
			}
		})
	}
}
