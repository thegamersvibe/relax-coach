package score

import (
	"slices"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// answeredHealing credits healing that answered damage (scoring 1.10.5,
// healer Output). Each roster player carries a damage debt for the pull:
// every landed damage line on him (never the swing-source stream) adds its
// amount minus overkill, except an admitted hit of an avoidable per-spell
// mechanic that applies to his role (cfg.AvoidableHits), so repairing
// avoidable damage earns nothing. Officer settings never change that: a
// switched-off or weight-0 ability still earns no answered healing, so an
// officer switch never raises one healer's share and lowers the others'
// (COMPILED D29, owner ruling O1). A heal on
// him credits min(effective, debt) to the heal's owner (a summon's healing is
// its owner's) and lowers the debt; a consumed absorb credits its full
// amount to the caster's owner and adds no debt (the shield took the damage
// before it landed). The debt never expires inside the pull. Healing after
// HealingCreditEndMs is not credited, as for the low-health measure.
func answeredHealing(f model.Fight, all map[string]*playerView, c cfg.Config) {
	admitted := admittedAvoidable(f, all, c)
	idx := make([]int, len(f.Events))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return f.Events[idx[a]].TimeMs < f.Events[idx[b]].TimeMs })
	debt := map[string]int64{}
	end := HealingCreditEndMs(f)
	for _, i := range idx {
		e := f.Events[i]
		target := all[e.Dst.ID]
		if target == nil {
			continue
		}
		switch {
		case e.Kind == model.Damage && e.Stream != model.SwingSource:
			if !admitted[i] {
				debt[e.Dst.ID] += effective(e.Amount, e.Overkill)
			}
		case e.Kind == model.Heal && e.TimeMs <= end:
			credit := min(effective(e.Amount, e.Overheal), debt[e.Dst.ID])
			debt[e.Dst.ID] -= credit
			id := owner(f, e.Src.ID)
			if v := all[id]; v != nil {
				v.answered += credit
				if id == e.Dst.ID {
					v.selfAnswered += credit
				}
			}
		case e.Kind == model.Absorb && e.TimeMs <= end:
			if v := all[owner(f, e.Caster.ID)]; v != nil {
				v.answeredAbsorb += effective(e.Amount, model.Opt{})
			}
		}
	}
}

// admittedAvoidable is the set of event indices answeredHealing keeps out of
// the debt: admitted hits (cfg.AvoidableHits) of the encounter's avoidable
// per-spell mechanics on a player of a role the mechanic applies to,
// whatever weight officers gave it (COMPILED D29). A fight with a backward
// clock step admits nothing (the avoidable part is unmeasured there too).
func admittedAvoidable(f model.Fight, all map[string]*playerView, c cfg.Config) map[int]bool {
	out := map[int]bool{}
	rule, ok := c.Encounter(f.EncounterID)
	if !ok || !cfg.Monotonic(f.Events) {
		return out
	}
	for _, m := range rule.Mechanics {
		if !m.Avoidable || m.Spell.ID <= 0 {
			continue
		}
		for i := range cfg.AvoidableHits(f.Events, m, f.Combatants) {
			if v := all[f.Events[i].Dst.ID]; v != nil && (len(m.Roles) == 0 || slices.Contains(m.Roles, v.role)) {
				out[i] = true
			}
		}
	}
	return out
}
