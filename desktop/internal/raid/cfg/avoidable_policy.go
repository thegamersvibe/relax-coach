package cfg

import (
	"fmt"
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

// A site's vocabulary cannot authorize a mechanic absent in this rule bundle.
// Refuse the whole document rather than silently keeping or inventing a charge.
func validateHostedAvoidable(a *HostedAvoidable, base *Config) error {
	if a == nil {
		return nil
	}
	out := collectHostedRefusals(func(no func(string, string)) {
		for i, r := range a.Abilities {
			at := fmt.Sprintf("$.avoidable.abilities[%d]", i)
			e, ok := base.Encounter(r.EncounterID)
			if !ok {
				no("unknown_encounter", at+".encounterId")
				continue
			}
			if !slices.ContainsFunc(e.Mechanics, func(m Mechanic) bool { return m.Spell.ID == r.SpellID && (m.Avoidable || m.Charge == ChargeCarrier) }) {
				no("unknown_avoidable_spell", at+".spellId")
			}
		}
		for i, id := range a.ProgressBosses {
			if _, ok := base.Encounter(id); !ok {
				no("unknown_encounter", fmt.Sprintf("$.avoidable.progressBosses[%d]", i))
			}
		}
	})
	if len(out) > 0 {
		return &HostedRulesError{out}
	}
	return nil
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
