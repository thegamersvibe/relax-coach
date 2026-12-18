package pipeline

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// NightExplanations projects the scored evidence, never re-scores it. Both
// producers call this while the live death rows and avoidable tallies exist.
func NightExplanations(run fights.Run, scores []model.NightScore, deaths []DeathView, avoid AvoidTally, dropped []model.DroppedPull, c cfg.Config) (map[string]result.Explanation, error) {
	if run.Kind != model.RunRaid {
		return nil, nil
	}
	skips := playerEvidenceSkips(run.Kind, run.Fights, dropped, c)
	counted := avoid.Without(skips)
	deaths = countedDeaths(deaths, skips)
	fightsByID := map[string]model.Fight{}
	for _, f := range run.Fights {
		fightsByID[f.ID] = f
	}
	byID := map[string]model.NightScore{}
	for _, s := range scores {
		byID[s.PlayerID] = s
	}
	out := map[string]result.Explanation{}
	for _, a := range (result.Input{Kind: run.Kind, Fights: run.Fights, Roster: run.Roster}).NightRoster() {
		s := byID[a.ID]
		summary, err := score.NightRoleParts(run.Kind, run.Fights, s, c)
		if err != nil {
			return nil, err
		}
		var mine []DeathView
		for _, d := range deaths {
			if d.Player == a.Name && d.Fight != "trash" {
				mine = append(mine, d)
			}
		}
		why, next := ExplainPlayer(ExplainInput{Night: s, Summary: summary, Fights: fightsByID, Deaths: mine, Avoidable: counted.Player[a.ID], AvoidRoles: counted.Roles, DamageTaken: counted.Taken[a.ID], Config: c, RunKind: run.Kind, MeleeCells: meleeCellsReady, Swings: counted.Swings})
		if len(why)+len(next) > 0 {
			out[a.ID] = result.Explanation{Why: why, Next: next}
		}
	}
	return out, nil
}

func raiderCard(_ []model.Actor, in ExplainInput) ([]string, []string) { return ExplainPlayer(in) }
