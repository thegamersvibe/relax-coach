package pipeline

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// playerEvidenceSkips lists the pulls a player's own Why evidence (counted
// deaths, avoidable hits, damage taken) leaves out: the not-engaged dropped
// pulls. (red stub)
func playerEvidenceSkips(runKind model.RunKind, fights []model.Fight, dropped []model.DroppedPull, c cfg.Config) []model.DroppedPull {
	return dropped
}
