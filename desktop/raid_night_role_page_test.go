package main

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// The second opinion's probe through the real page: one boss fight as tank
// (beside a second tank) and two trash pulls as dps. The night is scored from
// the tank fight, so the card's role and its night-by-part table say tank.
func TestRaidPageRoleIsElectedNightRole(t *testing.T) {
	c := raidPrepConfig(t)
	boss := mt.Creature("Training Colossus", 42)
	players := []model.Actor{mt.Player("Alia-Stone-PvP-EU"), mt.Player("Bram-Oak-Hill-PvP-EU"), mt.Player("Cato-PvP-EU")}
	var run []model.Fight
	for i, roles := range [][]string{{"tank", "tank", "dps"}, {"dps", "tank", "dps"}, {"dps", "tank", "dps"}} {
		start := int64(1800000000000 + i*120000)
		f := model.Fight{ID: fmt.Sprint(start), StartMs: start, EndMs: start + 60000, InstanceID: 99, GroupSize: 10, Players: players, Roles: map[string]string{}}
		target := mt.Creature("Training Dummy", 77)
		if i == 0 {
			f.Name, f.EncounterID, f.Boss, f.Success, f.DurationMs, f.BossUnits = "Training Colossus", 42, true, model.Some(1), model.Some(60000), []string{boss.ID}
			target = boss
		}
		for j, p := range players {
			f.Roles[p.ID] = roles[j]
			f.Events = append(f.Events, model.Event{TimeMs: start, Kind: model.CastSuccess, Src: p, SpellID: 123, SpellName: "Training Bolt"},
				model.Event{TimeMs: start + 1000, Kind: model.Damage, Src: p, Dst: target, Amount: model.Some(int64(100 * (j + 1)))})
		}
		run = append(run, f)
	}
	r := fights.Run{Kind: model.RunRaid, InstanceID: 99, StartMs: run[0].StartMs, EndMs: run[2].EndMs, Logger: players[0], Roster: players, Fights: run}
	n := score.Score(r.Fights, nil, nil, c)[0]
	if n.PlayerID != players[0].ID || !n.Tenths.Present || n.Tenths != score.Score(r.Fights[:1], nil, nil, c)[0].Tenths {
		t.Fatalf("fixture: night must be scored from the tank boss fight: %+v", n)
	}
	p, err := buildRaidPage(r, logfmt.ParseReport{}, nil, c)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rows := range [][]raidPlayerView{p.Ranked, p.Provisional, p.Unscored} {
		for _, row := range rows {
			if row.Name != players[0].Name {
				continue
			}
			found = true
			if row.Role != "tank" || row.NightReason != "" {
				t.Fatalf("card role %q reason %q; scored as tank", row.Role, row.NightReason)
			}
			// Tank mechanics weighs 35%, DPS mechanics 20% in the shipped rules.
			want, weight := strconv.FormatFloat(c.Scoring.Weights.Tank.Mechanics, 'f', -1, 64)+"%", ""
			for _, part := range row.NightParts {
				if part.Name == "Mechanics" {
					weight = part.Weight
				}
			}
			if weight != want || c.Scoring.Weights.Tank.Mechanics == c.Scoring.Weights.DPS.Mechanics {
				t.Fatalf("night table mechanics weight %q, want the tank's %q", weight, want)
			}
		}
	}
	if !found {
		t.Fatal("player row missing")
	}
}
