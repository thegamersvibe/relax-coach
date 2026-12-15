package score

import (
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// coreReason marks one fight that lacks a core part of its role. When another
// fight of the role measured that part, such a fight adds no weight, coverage
// or points to the night; it never unranks the night by itself.
func coreReason(fs model.FightScore, c cfg.Config) string {
	required := c.Scoring.CoreParts[fs.Role]
	if slices.Contains(fs.Flags, model.FlagOffTank) {
		required = []string{"mechanics"} // R2: an off-tank pull has no output
	}
	for _, required := range required {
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
// none of the night's fights for that role. Result applies it only to a night
// with a score; a night without one keeps "not enough measured data".
func (n *nightTotals) rankReason(role string, c cfg.Config) string {
	for _, required := range c.Scoring.CoreParts[role] {
		if !n.measured[required] {
			return model.CorePartReason(required)
		}
	}
	return ""
}
