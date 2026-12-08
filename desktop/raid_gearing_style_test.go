package main

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Owner ruling: Shockadin, Enhancement tank and Battle Mage are gearing
// styles, not specs. A player built that way gets his talent-tree spec, or
// unknown (fewer than the minimum points in one tab, or a tie), through the
// production path: fights.TalentSpecFor over talent-nodes.json tabs. The role
// stays measured: a boss melee share of 20% or more makes a tank only for a
// tank_capable spec, or, with the spec unknown, for a class that can tank.
func TestRaidGearingStyleBuildsResolveToTalentTree(t *testing.T) {
	c := identityConfig(t)
	const paladin, shaman, mage = "1100", "1082", "1112"
	for _, tc := range []struct {
		name     string
		talents  [][3]int64
		share    int64
		spec     string
		wantRole string
	}{
		// Paladin tabs: holy, protection, retribution.
		{"shockadin deep holy", tankSpecTalents(t, c, paladin, 31, 0, 20), 0, "PALADIN.holy", "dps"},
		{"shockadin deep retribution", tankSpecTalents(t, c, paladin, 20, 0, 31), 40, "PALADIN.retribution", "dps"},
		{"shockadin split below the minimum", tankSpecTalents(t, c, paladin, 25, 1, 25), 40, "", "tank"},
		// Shaman tabs: elemental, enhancement, restoration.
		{"enhancement tank at share", tankSpecTalents(t, c, shaman, 0, 31, 20), 25, "SHAMAN.enhancement", "tank"},
		{"enhancement tank below share", tankSpecTalents(t, c, shaman, 0, 31, 20), 19, "SHAMAN.enhancement", "dps"},
		{"enhancement tank shallow", tankSpecTalents(t, c, shaman, 0, 30, 21), 25, "", "tank"},
		// Mage tabs: arcane, fire, frost.
		{"battle mage arcane", tankSpecTalents(t, c, mage, 31, 0, 20), 40, "MAGE.arcane", "dps"},
		{"battle mage fire", tankSpecTalents(t, c, mage, 0, 31, 20), 40, "MAGE.fire", "dps"},
		{"battle mage frost", tankSpecTalents(t, c, mage, 20, 0, 31), 40, "MAGE.frost", "dps"},
		{"battle mage split below the minimum", tankSpecTalents(t, c, mage, 20, 20, 11), 40, "", "dps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := raidFightParams(c)
			p.DetailsFor = func(model.Fight) bool { return true }
			r, err := fights.Build(tankSpecFight(true, 100000, tc.share, tc.talents), p)
			if err != nil || len(r.Runs) != 1 || len(r.Runs[0].Fights) != 1 {
				t.Fatalf("segmentation: %v", err)
			}
			f := r.Runs[0].Fights[0]
			if got := f.Specs[tankSpecPlayer.ID]; got != tc.spec {
				t.Fatalf("spec=%q want %q", got, tc.spec)
			}
			if got := p.SpecFor(f, tankSpecPlayer.ID); got != tc.spec {
				t.Fatalf("SpecFor=%q want %q", got, tc.spec)
			}
			if got := tankSpecRoles(t, tankSpecFight(true, 100000, tc.share, tc.talents)); len(got) != 1 || got[0] != tc.wantRole {
				t.Fatalf("roles=%v want %q", got, tc.wantRole)
			}
		})
	}
}
