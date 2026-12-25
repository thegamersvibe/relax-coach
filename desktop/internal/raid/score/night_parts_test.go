package score_test

import (
	"math/big"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func nightPartFight(id, role string, tenths int64) model.FightScore {
	return model.FightScore{FightID: id, PlayerID: "a", Role: role, Tenths: model.Some(700), Parts: []model.Part{{Name: "output", Tenths: model.Some(tenths)}}}
}

// The page's role is the score's elected role: boss-fight count first, then
// all fights; kill/wipe and low-confidence weights never vote.
func TestNightRolePartsUsesElectedRole(t *testing.T) {
	c := config(t)
	c.Scoring.Night.KillWeight = 2
	c.Scoring.Night.WipeWeight = .5
	c.Scoring.Confidence.ShortFightWeight = .25
	fights := []model.Fight{{ID: "kill", Boss: true, Success: model.Some(1)}, {ID: "wipe", Boss: true, Success: model.Some(0)}, {ID: "trash"}, {ID: "unscored", Boss: true, Success: model.Some(1)}}
	n := model.NightScore{PlayerID: "a", Fights: []model.FightScore{nightPartFight("kill", "tank", 700), nightPartFight("wipe", "healer", 400), nightPartFight("trash", "dps", 800), nightPartFight("unscored", "dps", 800)}}
	n.Fights[3].Tenths = model.Opt{}
	// 1.9.11 R1: the boss pull he tanked (kill, 70) counts in his dps night
	// at its weight beside the dps boss pull (80), and from 1.10.4 so does
	// the boss pull he healed (wipe, 40; a progress wipe weighs as a kill);
	// trash keeps its 0.05 share: .95*(2*70+2*40+2*80)/6 + .05*80 = 385/6,
	// or with the tank kill's short weight (2*.25)
	// .95*(.5*70+2*40+2*80)/4.5 + .05*80 = 1117/18.
	for _, tc := range []struct {
		flags []string
		want  *big.Rat
	}{{nil, big.NewRat(385, 6)}, {[]string{"lowConfidenceFight"}, big.NewRat(1117, 18)}} {
		n.Fights[0].Flags = tc.flags
		got, err := score.NightRoleParts(model.RunRaid, fights, n, c)
		// Bosses tie 1/1/1; dps wins on all fights (2), whatever the weights.
		if err != nil || got.Role != "dps" || got.Split || got.Parts["output"].Cmp(tc.want) != 0 {
			t.Fatalf("elected role %+v %v", got, err)
		}
	}
	n.Fights = n.Fights[:3]
	n.Fights[2].Role = "tank"
	got, err := score.NightRoleParts(model.RunRaid, fights, n, c)
	if err != nil || got.Role != "tank" || got.Split {
		t.Fatalf("boss tie broken by all fights %+v %v", got, err)
	}
	n.Fights = n.Fights[:2]
	got, err = score.NightRoleParts(model.RunRaid, fights, n, c)
	if err != nil || got.Role != "" || !got.Split || len(got.Parts) != 0 {
		t.Fatalf("complete tie %+v %v", got, err)
	}
	got, err = score.NightRoleParts(model.RunRaid, fights, model.NightScore{PlayerID: "a"}, c)
	if err != nil || got.Role != "" || got.Split || len(got.Parts) != 0 {
		t.Fatalf("no role rows %+v %v", got, err)
	}
}

// One source of truth: whatever role and tie the scorer elected, the page
// summary reports the same, including zero-weight fights (which still vote).
func TestNightRolePartsMatchesScoredRole(t *testing.T) {
	c := tunedScoring(t, func(m map[string]any) {
		m["night"].(map[string]any)["wipe_weight"] = 0
	})
	for _, tc := range []struct {
		name       string
		roles      []string
		healerKill bool
		wantRole   string
	}{
		{name: "single_wipe_role", roles: []string{"tank"}, wantRole: "tank"},
		{name: "two_wipe_roles", roles: []string{"tank", "healer"}},
		{name: "kill_and_zero_weight_wipe_tie", roles: []string{"tank", "healer"}, healerKill: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var fights []model.Fight
			for _, role := range tc.roles {
				f := fixture(role)
				f.ID, f.Success = role, model.Some(0)
				if role == "healer" && tc.healerKill {
					f.Success = model.Some(1)
				}
				fights = append(fights, f)
			}
			nights := score.Score(fights, nil, nil, c)
			if len(nights) != 1 || len(nights[0].Fights) != len(fights) {
				t.Fatal("need the same player in every scored fight")
			}
			got, err := score.NightRoleParts(model.RunRaid, fights, nights[0], c)
			varies := nights[0].UnrankedReason == "role varies"
			if err != nil || got.Role != tc.wantRole || got.Split != varies || got.Split != (tc.wantRole == "") {
				t.Fatalf("page role=%q split=%v; scored reason=%q error=%v", got.Role, got.Split, nights[0].UnrankedReason, err)
			}
		})
	}
}

// Second-opinion probe: one boss as tank (with a second tank) and two trash
// pulls as dps. The night is scored from the tank fight, so the page says tank
// and its by-part table holds the tank fight's parts only.
func TestNightRolePartsProbeTankBossDpsTrash(t *testing.T) {
	c := config(t)
	boss := fixture("tank", "tank", "dps")
	boss.ID = "boss"
	fights := []model.Fight{boss}
	for i := 0; i < 2; i++ {
		f := fixture("dps", "tank", "dps")
		f.ID, f.Boss = "trash-"+string(rune('a'+i)), false
		fights = append(fights, f)
	}
	a := boss.Players[0]
	n := playerScore(t, score.Score(fights, nil, nil, c), a)
	tankOnly := playerScore(t, score.Score(fights[:1], nil, nil, c), a)
	if n.Tenths != tankOnly.Tenths || !n.Tenths.Present {
		t.Fatalf("night not scored from the tank fight: %v vs %v", n.Tenths, tankOnly.Tenths)
	}
	got, err := score.NightRoleParts(model.RunRaid, fights, n, c)
	want, werr := score.NightRoleParts(model.RunRaid, fights[:1], tankOnly, c)
	if err != nil || werr != nil || got.Role != "tank" || got.Split || len(got.Parts) == 0 || len(got.Parts) != len(want.Parts) {
		t.Fatalf("page summary %+v %v; tank-only %+v %v", got, err, want, werr)
	}
	for name, v := range want.Parts {
		if got.Parts[name] == nil || got.Parts[name].Cmp(v) != 0 {
			t.Fatalf("part %s from off-role fights: %v vs %v", name, got.Parts[name], v)
		}
	}
}

func TestNightRolePartsGroups(t *testing.T) {
	c := config(t)
	c.Scoring.Night.KillWeight = 2
	c.Scoring.Night.WipeWeight = .5
	c.Scoring.Night.ProgressRule = "off" // E3: pins the flat wipe weight
	c.Scoring.Confidence.ShortFightWeight = .25
	c.Scoring.Night.TrashShare = .2
	c.Scoring.Night.MaxTrashShare = .1
	c.Scoring.Night.MinBossShare = .95
	fights := []model.Fight{{ID: "kill", Boss: true, Success: model.Some(1)}, {ID: "wipe", Boss: true, Success: model.Some(0)}, {ID: "trash"}, {ID: "missing", Boss: true}, {ID: "offrole"}}
	n := model.NightScore{PlayerID: "a", Fights: []model.FightScore{nightPartFight("kill", "dps", 900), nightPartFight("wipe", "dps", 300), nightPartFight("trash", "dps", 500), nightPartFight("missing", "dps", 0), nightPartFight("offrole", "tank", 0)}}
	n.Fights[1].Flags = []string{"lowConfidenceFight"}
	n.Fights[2].Coverage = 1 // part means do not acquire an extra coverage weight
	n.Fights[3].Parts[0].Tenths = model.Opt{}
	n.Fights[0].Parts = append(n.Fights[0].Parts, model.Part{Name: "mechanics", Tenths: model.Some(641)}, model.Part{Name: "utility"})
	n.Fights[2].Parts = append(n.Fights[2].Parts, model.Part{Name: "preparation", Tenths: model.Some(777)})
	got, err := score.NightRoleParts(model.RunRaid, fights, n, c)
	// Boss (90*2 + 30*.125)/2.125 = 1470/17. Join .95 boss + .05*50 = 1439/17.
	if err != nil || got.Role != "dps" || got.Parts["output"].Cmp(big.NewRat(1439, 17)) != 0 || len(got.Parts) != 3 || got.Parts["mechanics"].Cmp(big.NewRat(641, 10)) != 0 || got.Parts["preparation"].Cmp(big.NewRat(777, 10)) != 0 {
		t.Fatalf("exact groups %+v error %v", got, err)
	}
	// Retain a measured part from an otherwise unscored fight in the night role.
	n.Fights[2].Tenths = model.Opt{}
	got, err = score.NightRoleParts(model.RunRaid, fights, n, c)
	if err != nil || got.Parts["output"].Cmp(big.NewRat(1439, 17)) != 0 {
		t.Fatalf("measured part discarded %+v %v", got, err)
	}
}

func TestNightRolePartsMissingMetadata(t *testing.T) {
	n := model.NightScore{PlayerID: "a", Fights: []model.FightScore{nightPartFight("missing", "dps", 700)}}
	got, err := score.NightRoleParts(model.RunRaid, nil, n, config(t))
	if err == nil || got.Role != "" || len(got.Parts) != 0 {
		t.Fatalf("missing metadata invented a group: %+v %v", got, err)
	}
}

func TestNightRolePartsSingle(t *testing.T) {
	n := model.NightScore{PlayerID: "a", Fights: []model.FightScore{nightPartFight("kill", "dps", 753)}}
	got, err := score.NightRoleParts(model.RunRaid, []model.Fight{{ID: "kill", Boss: true, Success: model.Some(1)}}, n, config(t))
	if err != nil || got.Role != "dps" || got.Split || len(got.Parts) != 1 || got.Parts["output"].Cmp(big.NewRat(753, 10)) != 0 {
		t.Fatalf("single summary %+v error %v", got, err)
	}
}
