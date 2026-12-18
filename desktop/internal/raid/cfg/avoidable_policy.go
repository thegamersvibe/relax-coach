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
	out.abilityAt = slices.Clone(a.abilityAt)
	out.bossAt = slices.Clone(a.bossAt)
	return &out
}

// entryAt is the document index of the i-th kept entry (i itself when unknown).
func entryAt(index []int, i int) int {
	if i < len(index) {
		return index[i]
	}
	return i
}

// applicableHostedAvoidable keeps the entries this rule bundle can apply. A
// site's vocabulary cannot authorize a mechanic absent from the loaded bundle,
// so such an entry (or a progress boss the bundle does not have) is dropped
// and recorded, never kept and never a charge invented for it; the rest of
// the policy and the officers' other rules still apply.
func applicableHostedAvoidable(a *HostedAvoidable, base *Config) (*HostedAvoidable, []HostedRefusal) {
	if a == nil {
		return nil, nil
	}
	out := &HostedAvoidable{Enabled: a.Enabled}
	var dropped []HostedRefusal
	for i, r := range a.Abilities {
		at := fmt.Sprintf("$.avoidable.abilities[%d]", entryAt(a.abilityAt, i))
		e, ok := base.Encounter(r.EncounterID)
		if !ok {
			dropped = append(dropped, HostedRefusal{"unknown_encounter", at + ".encounterId"})
			continue
		}
		if !slices.ContainsFunc(e.Mechanics, func(m Mechanic) bool { return m.Spell.ID == r.SpellID && (m.Avoidable || m.Charge == ChargeCarrier) }) {
			dropped = append(dropped, HostedRefusal{"unknown_avoidable_spell", at + ".spellId"})
			continue
		}
		out.Abilities, out.abilityAt = append(out.Abilities, r), append(out.abilityAt, entryAt(a.abilityAt, i))
	}
	for i, id := range a.ProgressBosses {
		if _, ok := base.Encounter(id); !ok {
			dropped = append(dropped, HostedRefusal{"unknown_encounter", fmt.Sprintf("$.avoidable.progressBosses[%d]", entryAt(a.bossAt, i))})
			continue
		}
		out.ProgressBosses, out.bossAt = append(out.ProgressBosses, id), append(out.bossAt, entryAt(a.bossAt, i))
	}
	return out, dropped
}

// HostedAvoidableDropped lists the officer avoidable entries the hosted
// document carried that this config does not apply, with the reason and the
// entry's path (nil when nothing was dropped or no document is laid over).
func (c *Config) HostedAvoidableDropped() []HostedRefusal {
	return slices.Clone(c.readOnly().avoidableDropped)
}

// HostedAvoidableDroppedEntries is how many officer avoidable entries are not
// applied: one per entry however many refusals it has, and every entry of a
// section dropped whole (at least 1). Unlike the refusal record it is never
// capped. The desktop log and the worker's avoidable_dropped:<n> report it.
func (c *Config) HostedAvoidableDroppedEntries() int {
	return c.readOnly().avoidableDroppedEntries
}

// AvoidableAdjustment returns the penalty multiplier and officer explanation.
// The built-in policy is unchanged unless a hosted document explicitly reduces
// it. Disabled measures are excluded, not awarded a perfect score. This is a
// scoring policy: death review retains the evidence but excuses a zero-weight
// mechanic's otherwise avoidable death. Positive weights scale damage only.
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
