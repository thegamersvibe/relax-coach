package result

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

// NightRoster projects a raid's fight-local participants onto its night players.
// A player must participate in at least one boss fight (including a partial boss).
// Non-raid runs keep their per-run roster. The caller's slices are not changed.
func (in Input) NightRoster() []model.Actor {
	bossPlayers := map[string]bool{}
	for _, f := range in.Fights {
		if f.Boss {
			for _, p := range f.Players {
				bossPlayers[p.ID] = true
			}
		}
	}
	roster := []model.Actor{}
	for _, p := range in.Roster {
		if in.Kind != model.RunRaid || bossPlayers[p.ID] {
			roster = append(roster, p)
		}
	}
	return roster
}
