package cfg_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The shipped list holds every Forever party and raid map, and listing never
// makes a small group a raid: a listed raid whose group is at most
// raid_group_size_above answers as the unlisted map would (unknown, not
// listed). Group 0 carries no size evidence and keeps the listed kind (a
// fight's run context asks that way).
func TestInstanceKindFullList(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	for _, tc := range []struct {
		id, group int64
		kind      model.RunKind
		listed    bool
	}{
		// Molten Core: a three-player farm is not a raid night.
		{409, 3, model.RunUnknown, false}, {409, 5, model.RunUnknown, false},
		{409, 0, model.RunRaid, true}, {409, 6, model.RunRaid, true}, {409, 40, model.RunRaid, true},
		{249, 2, model.RunUnknown, false}, {249, 40, model.RunRaid, true},
		// Shadowfang Keep caps at 10: a listed dungeon stays a dungeon.
		{33, 8, model.RunDungeon, true}, {33, 3, model.RunDungeon, true},
		// Blackrock Spire: one map for LBRS (5) and UBRS (10), so group size decides.
		{229, 10, model.RunRaid, false}, {229, 5, model.RunUnknown, false},
		// Hyjal and the Barrow Deeps keep their kind at raid size.
		{2981, 0, model.RunRaid, true}, {2981, 20, model.RunRaid, true}, {2981, 3, model.RunUnknown, false},
		{3052, 0, model.RunRaid, true}, {3052, 7, model.RunRaid, true},
		{329, 5, model.RunDungeon, true},
	} {
		if kind, listed := c.InstanceKind(tc.id, tc.group); kind != tc.kind || listed != tc.listed {
			t.Errorf("instance %d group %d: kind=%v listed=%v want %v %v", tc.id, tc.group, kind, listed, tc.kind, tc.listed)
		}
	}
	raids, dungeons := 0, 0
	for _, i := range c.Instances.Instances {
		// Blackrock Spire (229) is left out on purpose: the client calls the
		// map a party instance, so listing it would turn 10-player UBRS
		// pulls into dungeon runs.
		if i.ID == 229 {
			t.Fatal("Blackrock Spire 229 must stay unlisted")
		}
		if i.Kind == "raid" {
			raids++
		} else {
			dungeons++
		}
	}
	if raids != 14 || dungeons != 27 {
		t.Fatalf("raids=%d dungeons=%d want 14 27", raids, dungeons)
	}
}
