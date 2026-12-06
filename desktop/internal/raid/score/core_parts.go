package score

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// coreReason marks one fight that lacks a core part of its role. Such a fight
// keeps its night weight but adds no coverage or points; it never unranks the
// night by itself.
func coreReason(fs model.FightScore, c cfg.Config) string {
	for _, required := range c.Scoring.CoreParts[fs.Role] {
		measured := false
		for _, p := range fs.Parts {
			if p.Name == required && p.Tenths.Present {
				measured = true
			}
		}
		if !measured {
			return model.CorePartReason(required)
		}
	}
	return ""
}

// rankReason blocks a rank only when a core part of the role was measured in
// none of the night's fights for that role. A night with no scored fight keeps
// the generic "not enough measured data" reason from rank.
func (n *nightTotals) rankReason(role string, c cfg.Config) string {
	if !n.scored {
		return ""
	}
	for _, required := range c.Scoring.CoreParts[role] {
		if !n.measured[required] {
			return model.CorePartReason(required)
		}
	}
	return ""
}
