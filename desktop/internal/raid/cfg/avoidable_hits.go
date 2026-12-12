package cfg

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

// AvoidableHits returns the indices of the events that are admitted hits of
// one avoidable per-spell mechanic: landed, sourced (never environmental),
// non-melee damage of its spell id that passes ReactionMs and the exempt
// aura. Death (ownership) and score (avoidable damage) both read it.
func AvoidableHits(events []model.Event, m Mechanic) map[int]bool {
	out := map[int]bool{}
	if !m.Avoidable || m.Spell.ID <= 0 {
		return out
	}
	exempt := m.ExemptAura > 0 && m.ExemptAfterMs != nil
	previous := map[string]int64{} // player -> last hit of the spell (counted or not)
	held := map[string]bool{}
	removed := map[string]int64{}
	for i, e := range events {
		if exempt && e.SpellID == m.ExemptAura {
			switch e.Kind {
			case model.AuraApplied:
				held[e.Dst.ID] = true
			case model.AuraRemoved:
				held[e.Dst.ID] = false
				removed[e.Dst.ID] = e.TimeMs
			}
			continue
		}
		if e.Kind != model.Damage || e.Stream == model.SwingSource || e.SpellID != m.Spell.ID || e.Src.ID == "" {
			continue
		}
		last, seen := previous[e.Dst.ID]
		previous[e.Dst.ID] = e.TimeMs
		if m.ReactionMs != nil && (!seen || e.TimeMs-last > *m.ReactionMs) {
			continue
		}
		if exempt {
			if held[e.Dst.ID] {
				continue
			}
			if at, ok := removed[e.Dst.ID]; ok && e.TimeMs-at <= *m.ExemptAfterMs {
				continue
			}
		}
		out[i] = true
	}
	return out
}
