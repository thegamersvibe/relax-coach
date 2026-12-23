package death

import (
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func init() { Register(2, avoidable) }

// candidates keeps the last landed damage and the strictly-majority spell,
// over the victim's damage in the window that is not on his corpse
// (c.view.corpse, cfg.CorpseHits): a hit taken while dead is neither the
// killing blow, nor in the majority total, nor the majority representative,
// for every mechanic. Iterating the lines, not a map, gives a stable
// representative source.
func candidates(c *context) (killing *model.Event, spells []model.Event) {
	amounts := map[int64]int64{}
	var total int64
	for j, e := range c.view.events[c.start : c.end+1] {
		i := c.start + j
		if !damage(e) || e.Dst.ID != c.victim.ID || c.view.corpse[i] {
			continue
		}
		killing = &c.view.events[i]
		n := effective(e)
		amounts[e.SpellID] += n
		total += n
	}
	if killing == nil {
		return nil, nil
	}
	spells = append(spells, *killing)
	for j, e := range c.view.events[c.start : c.end+1] {
		i := c.start + j
		if !damage(e) || e.Dst.ID != c.victim.ID || c.view.corpse[i] || e.SpellID == killing.SpellID {
			continue
		}
		if amounts[e.SpellID] > total-amounts[e.SpellID] {
			spells = append(spells, e)
			break
		}
	}
	return killing, spells
}
func avoidable(c *context) verdict {
	killing, spells := candidates(c)
	if killing == nil || killing.Src.ID == "" {
		return verdict{}
	}
	// A qualifying carrier killing blow on someone else is the carrier's,
	// whatever spell holds the victim's majority.
	held := carrier(c)
	if held.terminal { // excused carrier kill: do not substitute a majority spell
		return held
	}
	if held.owner == model.OwnerPlayer {
		return held
	}
	for n, e := range spells {
		// Environmental damage is never charged to the player or healers.
		if e.Src.ID == "" {
			continue
		}
		for _, m := range c.mechanics {
			if m.Spell.ID == e.SpellID && m.Avoidable && (len(m.Roles) == 0 || slices.Contains(m.Roles, c.view.f.Roles[c.victim.ID])) && admitted(c, m, n == 0) {
				return avoidableOwner(c, m, c.victim.Name)
			}
		}
	}
	return held
}

// Apply policy only to an otherwise established owner. An exemption is not
// proof of an unavoidable death, nor grounds to blame a different player or
// the healers. Keep the recap and stop attribution at the deciding mechanic.
func avoidableOwner(c *context, m cfg.Mechanic, name string) verdict {
	if c.policy != nil {
		if w, _ := c.policy.AvoidableAdjustment(c.view.f.EncounterID, m.Spell.ID); w == 0 {
			return verdict{cause: Unresolved, owner: model.OwnerUndecided, terminal: true}
		}
	}
	return verdict{cause: Avoidable, owner: model.OwnerPlayer, owners: []string{name}}
}

// admitted judges the causal event itself (cfg.AvoidableHits, over the fight
// so far so reaction_ms and the exempt aura see earlier lines): the killing
// blow must be an admitted hit, and a majority spell must hold the majority
// with its admitted damage alone. An earlier admitted hit never lends its
// admission to an exempt one. The total leaves out the corpse lines, as in
// candidates. Without admission fields every sourced hit is admitted, as
// before: candidates already chose the spell from live damage only.
// OnePerSource is an admission field too, but it limits the damage charge, not
// the death: the killing blow is judged without it, so a second contact of the
// same unit can own the death (scoring 1.12.0).
func admitted(c *context, m cfg.Mechanic, killing bool) bool {
	if m.ReactionMs == nil && m.ExemptAura == 0 && len(m.LockAuras) == 0 && !m.OnePerSource {
		return true
	}
	if killing {
		m.OnePerSource = false // m is this call's copy
	}
	hits := cfg.AvoidableHits(c.view.events[:c.end+1], m, c.view.f.Combatants)
	var spell, total int64
	last := -1
	for i := c.start; i <= c.end; i++ {
		e := c.view.events[i]
		if !damage(e) || e.Dst.ID != c.victim.ID || c.view.corpse[i] {
			continue
		}
		last = i
		n := effective(e)
		total += n
		if hits[i] {
			spell += n
		}
	}
	if killing {
		return last >= 0 && hits[last]
	}
	return spell > total-spell
}
