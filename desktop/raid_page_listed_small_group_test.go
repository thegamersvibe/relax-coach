package main

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// raidListedTrashLogZone is raidListedTrashLog with the zone line's name
// either written or nil (ZONE_CHANGE,99,nil,1): a log that names the run
// nowhere leaves the listing title to the configured label or the id.
func raidListedTrashLogZone(t *testing.T, members int, named bool) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	zone := fixture.Nil
	if named {
		zone = fixture.Text("Training Instance")
	}
	fixture.Write(&raw, at, 3, "ZONE_CHANGE", fixture.Number(99), zone, fixture.Number(1))
	enemy := model.Actor{ID: "Creature-0-1-99-1-900001-000001", Name: "Training Guard", Flags: 0xa48}
	for i := 0; i < members; i++ {
		player := model.Actor{ID: "Player-999-FA001ABC", Name: "Alia-PvP-EU", Flags: 0x511}
		if i > 0 {
			player = model.Actor{ID: fmt.Sprintf("Player-999-FA0020%02d", i), Name: fmt.Sprintf("Member%d-PvP-EU", i), Flags: 0x514}
		}
		fields := append(fixture.Actor(player), fixture.Actor(enemy)...)
		for _, n := range []int64{87, 99, -1, 1, 0, 0, 0, 0, 0, 0} {
			fields = append(fields, fixture.Number(n))
		}
		fixture.Write(&raw, at.Add(time.Duration(i)*time.Second), 3, "SWING_DAMAGE_LANDED", fields...)
	}
	fixture.Write(&raw, at.Add(2*time.Minute), 3, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Training Outdoors"), fixture.Number(1))
	return raw.Bytes()
}

// The listing reads a listed raid at the run's largest group, as the fights
// package does: at raid_group_size_above (5) or fewer the run gets no
// listed-raid no-boss notice; one member more makes it the listed raid. The
// configured label names a listed map whatever the run's size (a small run is
// no raid, but the map is listed); a zone name in the log still names the run.
func TestRaidPageListedSmallGroupReadsUnlisted(t *testing.T) {
	accountConfigEnv(t)
	c := raidPrepConfig(t)
	c.Instances.Instances = []cfg.Instance{{ID: 99, Name: "Configured Training Label", Kind: "raid"}}
	if c.Instances.RaidGroupSizeAbove != 5 {
		t.Fatalf("fixture expects raid_group_size_above 5, got %d", c.Instances.RaidGroupSizeAbove)
	}
	for _, tc := range []struct {
		members int
		named   bool
		title   string
		notice  bool
	}{
		{5, false, "Configured Training Label", false},
		{6, false, "Configured Training Label", true},
		{5, true, "Training Instance", false},
		{6, true, "Training Instance", true},
	} {
		t.Run(fmt.Sprintf("members=%d/named=%v", tc.members, tc.named), func(t *testing.T) {
			pages, err := readRaidPages(bytes.NewReader(raidListedTrashLogZone(t, tc.members, tc.named)), nil, c)
			if err != nil || len(pages) != 1 {
				t.Fatalf("pages=%d err=%v", len(pages), err)
			}
			p := pages[0]
			if p.NonRaidLabel != "Unlisted instance run" || p.NightFile.Bytes != nil {
				t.Fatalf("trash-only run gained admission: label=%q", p.NonRaidLabel)
			}
			if p.Title != tc.title {
				t.Errorf("title=%q want %q", p.Title, tc.title)
			}
			if (p.NoBossNight != "") != tc.notice {
				t.Errorf("no-boss notice page=%q want notice=%v", p.NoBossNight, tc.notice)
			}
		})
	}
}
