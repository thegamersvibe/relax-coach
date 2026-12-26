package main

import (
	"io"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

var (
	tankSpecPlayer = tankSpecMember("Alia-Stone-PvP-EU")
	tankSpecOther  = tankSpecMember("Bram-Oak-Hill-PvP-EU")
	tankSpecGiant  = func() model.Actor {
		a := modeltest.Creature("Invented Granite Keeper", 81)
		a.Flags = 0x40 // REACTION_HOSTILE
		return a
	}()
)

// Raid nights admit only group members (#102); both fixture players carry
// party/raid flags, like the fights package fixtures.
func tankSpecMember(name string) model.Actor {
	a := modeltest.Player(name)
	a.Flags = 0x514
	return a
}

// One fight where the player deals damage and takes `share` of 100 landed
// hostile melee; talents, when present, are that fight's own snapshot.
func tankSpecFight(boss bool, at, share int64, talents [][3]int64) []model.Event {
	var es []model.Event
	var end model.Event
	if boss {
		var start model.Event
		start, end = modeltest.Encounter(model.Encounter{ID: at / 100000, Name: "Invented Spec Boss", InstanceID: model.Some(9043), Difficulty: 1, GroupSize: 10, FightMs: model.Some(1000), Success: model.Some(1)}, at, at+1000)
		es = append(es, start)
	}
	hit := modeltest.At(at+1).Src(tankSpecPlayer).Dst(tankSpecGiant).Damage(100, -1).Build()
	hit.InfoUnit, hit.HPMax = tankSpecGiant.ID, model.Some(1000)
	es = append(es, hit)
	if talents != nil {
		// Real logs write COMBATANT_INFO only at ENCOUNTER_START; a snapshot
		// before a pull's first combat line belongs to no fight, so the
		// synthetic trash snapshot sits inside the pull.
		es = append(es, modeltest.At(at+2).Info(model.Combatant{PlayerID: tankSpecPlayer.ID, Talents: talents}).Build())
	}
	es = append(es,
		modeltest.At(at+3).Src(tankSpecOther).Dst(tankSpecGiant).Damage(100, -1).Build(),
		modeltest.At(at+4).Src(tankSpecGiant).Dst(tankSpecOther).Damage(100-share, -1).Landed().Build())
	if share > 0 {
		es = append(es, modeltest.At(at+5).Src(tankSpecGiant).Dst(tankSpecPlayer).Damage(share, -1).Landed().Build())
	}
	if boss {
		es = append(es, end)
	}
	return es
}

// Roles of tankSpecPlayer per fight, identical through Build and Stream with
// the production fight parameters (real talent table, real primary specs).
func tankSpecRoles(t *testing.T, es []model.Event) []string {
	t.Helper()
	var out []string
	for _, stream := range []bool{false, true} {
		p := raidFightParams(identityConfig(t))
		p.DetailsFor = func(model.Fight) bool { return true }
		var streamed []string
		var r fights.Result
		var err error
		if stream {
			r, err = fights.Stream(strings.NewReader("synthetic"), func(r io.Reader, emit func(model.Event)) error {
				io.Copy(io.Discard, r)
				for _, e := range es {
					emit(e)
				}
				return nil
			}, p, func(s fights.StreamedFight) error {
				streamed = append(streamed, s.Fight.Roles[tankSpecPlayer.ID])
				return nil
			})
		} else {
			r, err = fights.Build(es, p)
		}
		if err != nil || len(r.Runs) != 1 {
			t.Fatalf("segmentation: %v runs=%d", err, len(r.Runs))
		}
		var roles []string
		for _, f := range r.Runs[0].Fights {
			roles = append(roles, f.Roles[tankSpecPlayer.ID])
		}
		if stream && strings.Join(streamed, ",") != strings.Join(roles, ",") {
			t.Fatalf("stream callback roles %v differ from run %v", streamed, roles)
		}
		if out != nil && strings.Join(out, ",") != strings.Join(roles, ",") {
			t.Fatalf("Build %v and Stream %v disagree", out, roles)
		}
		out = roles
	}
	return out
}

// tankSpecTalents spends synthetic points in the real tabs of one class tree
// (talent-nodes.json key), like identityTalents does for the warrior tree.
func tankSpecTalents(t *testing.T, c cfg.Config, tree string, totals ...int64) [][3]int64 {
	t.Helper()
	var out [][3]int64
	for i, total := range totals {
		for _, node := range c.TalentNodes.Trees[tree].Tabs[i].Nodes {
			rank := min(total, c.TalentNodes.MaxRanks[node])
			if rank > 0 {
				out = append(out, [3]int64{node, 1, rank})
				total -= rank
			}
		}
		if total != 0 {
			t.Fatal("synthetic tab cannot hold requested points")
		}
	}
	return out
}

// Boss: tank needs >=20% of boss melee; a known spec refuses tank only when it
// is outside specs.json tank_capable (it can never tank). Unknown spec: the
// share decides only for a tank-capable class (here from the talent tree).
func TestRaidBossTankUsesFightTalentSpec(t *testing.T) {
	c := identityConfig(t)
	const warrior, paladin, shaman, mage, druid = "1117", "1100", "1082", "1112", "1089"
	for _, tc := range []struct {
		name    string
		talents [][3]int64
		share   int64
		want    string
	}{
		{"protection warrior at share", tankSpecTalents(t, c, warrior, 0, 0, 31), 20, "tank"},
		{"protection warrior below share", tankSpecTalents(t, c, warrior, 0, 0, 31), 19, "tank"},
		// Ruling (b): arms is tank-capable, so the melee share decides (was dps).
		{"arms warrior 40% tanks", tankSpecTalents(t, c, warrior, 31, 0, 0), 40, "tank"},
		{"fury warrior 40% tanks", tankSpecTalents(t, c, warrior, 0, 31, 0), 40, "tank"},
		{"arms warrior below share", tankSpecTalents(t, c, warrior, 31, 0, 0), 19, "dps"},
		{"feral (bear) druid 30% tanks", tankSpecTalents(t, c, druid, 0, 31, 0), 30, "tank"},
		{"feral druid below share", tankSpecTalents(t, c, druid, 0, 31, 0), 19, "dps"},
		{"enhancement shaman 25% tanks", tankSpecTalents(t, c, shaman, 0, 31, 0), 25, "tank"},
		{"protection paladin 30% tanks", tankSpecTalents(t, c, paladin, 0, 31, 0), 30, "tank"},
		{"protection paladin below share", tankSpecTalents(t, c, paladin, 0, 31, 0), 19, "tank"},
		{"frost mage 40% never tanks", tankSpecTalents(t, c, mage, 0, 0, 31), 40, "dps"},
		{"retribution paladin 40% never tanks", tankSpecTalents(t, c, paladin, 0, 0, 31), 40, "dps"},
		{"elemental shaman 40% never tanks", tankSpecTalents(t, c, shaman, 31, 0, 0), 40, "dps"},
		{"balance druid 40% never tanks", tankSpecTalents(t, c, druid, 31, 0, 0), 40, "dps"},
		// Ruling: an unknown spec lets the share make a tank only for a class
		// that can tank; no talents and no class evidence: no tank from share.
		{"unknown spec and class: no tank from share", nil, 40, "dps"},
		{"shallow build is unknown spec, warrior class", tankSpecTalents(t, c, warrior, 0, 0, 30), 40, "tank"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tankSpecRoles(t, tankSpecFight(true, 100000, tc.share, tc.talents))
			if len(got) != 1 || got[0] != tc.want {
				t.Fatalf("boss roles=%v want %q", got, tc.want)
			}
		})
	}
}

// Trash: tank needs >=20% hostile melee plus a night tank role or a fight spec
// whose primary role is tank; otherwise the night role decides.
func TestRaidTrashTankUsesFightTalentSpec(t *testing.T) {
	c := identityConfig(t)
	prot, arms := identityTalents(t, c, 0, 0, 31), identityTalents(t, c, 31, 0, 0)
	frost := tankSpecTalents(t, c, "1112", 0, 0, 31)
	for _, tc := range []struct {
		name    string
		night   string
		talents [][3]int64
		share   int64
		want    string
	}{
		{"known tank spec with share overrides night dps", "dps", prot, 40, "tank"},
		{"known tank spec below share keeps night dps", "dps", prot, 19, "dps"},
		{"known non-tank spec with share is not tank", "dps", frost, 40, "dps"},
		// Tank-capable but not primary-tank: the night role still decides.
		{"tank-capable arms with share keeps night dps", "dps", arms, 40, "dps"},
		{"unknown spec: night dps decides", "dps", nil, 40, "dps"},
		{"unknown spec: night tank decides", "tank", nil, 40, "tank"},
		{"unknown spec: night tank decides below share", "tank", nil, 5, "tank"},
		// Ruling (a): a measured trash role is replaced by the night role.
		{"known non-tank spec: night tank still decides", "tank", frost, 40, "tank"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bossShare := int64(0)
			if tc.night == "tank" {
				bossShare = 100
			}
			// The boss snapshot is a shallow warrior build: spec unknown, class
			// warrior, so the boss melee share can make the night tank.
			shallow := tankSpecTalents(t, c, "1117", 0, 0, 30)
			es := append(tankSpecFight(true, 100000, bossShare, shallow), tankSpecFight(false, 300000, tc.share, tc.talents)...)
			got := tankSpecRoles(t, es)
			if len(got) != 2 || got[0] != tc.night || got[1] != tc.want {
				t.Fatalf("roles=%v want [%s %s]", got, tc.night, tc.want)
			}
		})
	}
}
