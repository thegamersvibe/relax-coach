package cfg

import (
	"slices"
	"strconv"
)

func cloneHostedAvoidable(a *HostedAvoidable) *HostedAvoidable {
	if a == nil {
		return nil
	}
	out := *a
	out.Abilities = slices.Clone(a.Abilities)
	out.ProgressBosses = slices.Clone(a.ProgressBosses)
	return &out
}

// AvoidableAdjustment returns the penalty multiplier and officer explanation.
// The built-in policy is unchanged unless a hosted document explicitly reduces
// it. Disabled measures are excluded, not awarded a perfect score. This is a
// scoring policy only: death review still sees the original mechanic evidence.
func (c *Config) AvoidableAdjustment(encounterID, spellID int64) (float64, string) {
	a := c.readOnly().avoidable
	if a == nil {
		return 1, ""
	}
	if !a.Enabled {
		return 0, "turned off by officers (global)"
	}
	if slices.Contains(a.ProgressBosses, encounterID) {
		return 0, "turned off by officers (progress boss)"
	}
	for _, r := range a.Abilities {
		if r.EncounterID != encounterID || r.SpellID != spellID {
			continue
		}
		if !r.Enabled {
			return 0, "turned off by officers"
		}
		if r.Weight != 1 {
			return r.Weight, "weight " + strconv.FormatFloat(r.Weight, 'g', -1, 64) + " set by officers"
		}
	}
	return 1, ""
}
