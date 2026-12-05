package score

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func coreReason(fs model.FightScore, c cfg.Config) string {
	for _, required := range c.Scoring.CoreParts[fs.Role] {
		measured := false
		for _, p := range fs.Parts {
			if p.Name == required && p.Tenths.Present {
				measured = true
			}
		}
		if !measured {
			return "core part not measured: " + required
		}
	}
	return ""
}

// Only positive-weight scored fights in a contributing group can block a rank.
// Partial/unscored fights already reduce coverage; they invent no core evidence.
func (n *nightTotals) rankReason(c cfg.Config) string {
	boss, trash := nightShares(n.trash.weight.Sign() > 0, c)
	if boss.Sign() > 0 && n.boss.rankReason != "" {
		return n.boss.rankReason
	}
	if trash.Sign() > 0 {
		return n.trash.rankReason
	}
	return ""
}
