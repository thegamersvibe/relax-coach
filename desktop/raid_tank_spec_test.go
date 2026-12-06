package main

import (
	"io"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

var (
	tankSpecPlayer = modeltest.Player("Alia-Stone-PvP-EU")
	tankSpecOther  = modeltest.Player("Bram-Oak-Hill-PvP-EU")
	tankSpecGiant  = func() model.Actor {
		a := modeltest.Creature("Invented Granite Keeper", 81)
		a.Flags = 0x40 // REACTION_HOSTILE
		return a
	}()
)

// One fight where the player deals damage and takes `share` of 100 landed
// hostile melee; talents, when present, are that fight's own snapshot.
func tankSpecFight(boss bool, at, share int64, talents [][3]int64) []model.Event {
	var es []model.Event
	var end model.Event
	if boss {
		var start model.Event
		start, end = modeltest.Encounter(model.Encounter{ID: at / 100000, Name: "Invented Spec Boss", InstanceID: model.Some(43), Difficulty: 1, GroupSize: 10, FightMs: model.Some(1000), Success: model.Some(1)}, at, at+1000)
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

func TestRaidBossTankUsesFightTalentSpec(t *testing.T) {
	c := identityConfig(t)
	for _, tc := range []struct {
		name    string
		talents [][3]int64
		share   int64
		want    string
	}{
		{"known tank spec at share", identityTalents(t, c, 0, 0, 31), 20, "tank"},
		{"known tank spec below share", identityTalents(t, c, 0, 0, 31), 19, "dps"},
		{"known non-tank spec never tanks", identityTalents(t, c, 31, 0, 0), 40, "dps"},
		{"unknown spec keeps measured tank", nil, 40, "tank"},
		{"shallow build is unknown spec", identityTalents(t, c, 0, 0, 30), 40, "tank"},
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
	for _, tc := range []struct {
		name    string
		night   string
		talents [][3]int64
		share   int64
		want    string
	}{
		{"known tank spec with share overrides night dps", "dps", prot, 40, "tank"},
		{"known tank spec below share keeps night dps", "dps", prot, 19, "dps"},
		{"known non-tank spec with share is not tank", "dps", arms, 40, "dps"},
		{"unknown spec: night dps decides", "dps", nil, 40, "dps"},
		{"unknown spec: night tank decides", "tank", nil, 40, "tank"},
		{"unknown spec: night tank decides below share", "tank", nil, 5, "tank"},
		// Ruling (a): a measured trash role is replaced by the night role.
		{"known non-tank spec: night tank still decides", "tank", arms, 40, "tank"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bossShare := int64(0)
			if tc.night == "tank" {
				bossShare = 100
			}
			es := append(tankSpecFight(true, 100000, bossShare, nil), tankSpecFight(false, 300000, tc.share, tc.talents)...)
			got := tankSpecRoles(t, es)
			if len(got) != 2 || got[0] != tc.night || got[1] != tc.want {
				t.Fatalf("roles=%v want [%s %s]", got, tc.night, tc.want)
			}
		})
	}
}
