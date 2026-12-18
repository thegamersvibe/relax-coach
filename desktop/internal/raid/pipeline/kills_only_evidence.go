package pipeline

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// playerEvidenceSkips lists the pulls a player's own Why evidence (counted
// deaths, avoidable hits, damage taken) leaves out: the not-engaged dropped
// pulls, and under the officers' Kills only rule every pull outside the
// night score (score.Counts), so the evidence reads the score's own
// contributing set. The raid-wide summary keeps the not-engaged list only.
func playerEvidenceSkips(runKind model.RunKind, fights []model.Fight, dropped []model.DroppedPull, c cfg.Config) []model.DroppedPull {
	out := append([]model.DroppedPull(nil), dropped...)
	for _, f := range fights {
		if !score.Counts(runKind, f, c) {
			out = append(out, model.DroppedPull{FightID: f.ID})
		}
	}
	return out
}
