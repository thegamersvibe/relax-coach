package score

import (
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// coreReason marks one fight that lacks a core part of its role. When another
// fight of the role measured that part, such a fight adds no weight, coverage
// or points to the night; it never unranks the night by itself. A part that is
// not applicable on the pull (N3: unclear druid form) does not drop it; the
// night still needs the part measured on some pull to rank (rankReason).
func coreReason(fs model.FightScore, c cfg.Config) string {
	list := c.Scoring.CoreParts[fs.Role]
	if slices.Contains(fs.Flags, model.FlagOffTank) {
		list = []string{"mechanics"} // R2: an off-tank pull has no output
	}
	for _, required := range list {
		measured := false
		for _, p := range fs.Parts {
			if p.Name == required && (p.Tenths.Present || p.OutputNotApplicable()) {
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
