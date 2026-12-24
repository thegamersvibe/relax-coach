package cfg

import (
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// lastTickMs: the log writes an effect's removal up to 1 ms before the damage
// of its last tick. A hit this close after the removal is still that tick.
const lastTickMs = 50

// AvoidableHits returns the indices of the events that are admitted hits of
// one avoidable per-spell mechanic: landed, sourced (never environmental),
// non-melee damage of its spell id that passes ReactionMs (and
// MinReactionMs), the exempt aura and the movement locks. Death (ownership)
// and score (avoidable damage) both read it. An aura (exempt or lock) is held
// from an APPLY or a REFRESH, or from the fight's pull-start snapshot
// (snapshot: the fight's COMBATANT_INFO), until its REMOVE. A hit on a
// corpse (Corpses: after the player's death and before he comes alive again
// by Revivals; a resurrection the log contradicts and never accepts leaves
// him a corpse to his next death or the fight end) is neither admitted nor
// warning history: a death ends a stay. A hit after a death with no later
// resurrection line keeps the earlier reading (the log may omit a
// self-resurrection). OnePerSource admits one hit per (spell, source unit,
// player) per fight; a corpse hit never uses up that key.
func AvoidableHits(events []model.Event, m Mechanic, snapshot []model.Combatant) map[int]bool {
	out := map[int]bool{}
	if !m.Avoidable || m.Spell.ID <= 0 {
		return out
	}
	exempt := m.ExemptAura > 0 && m.ExemptAfterMs != nil
	previous := map[string]int64{} // player -> last hit of the spell in this stay
	left := map[string]int64{}     // player -> removal of the spell's own aura, his stay's end
	held := map[string]bool{}
	removed := map[string]int64{}
	corpse := CorpseHits(events)
	if exempt {
		for _, c := range snapshot {
			if snapshotHolds(c, m.ExemptAura) {
				held[c.PlayerID] = true // held at the pull
			}
		}
	}
	locks := newLocks(m, snapshot)
	charged := map[[2]string]bool{} // OnePerSource: (source unit, player) already charged
	for i, e := range events {
		if locks.observe(e) {
			delete(previous, e.Dst.ID) // a lock ends the stay either way
			continue
		}
		if e.IsDeath() {
			delete(previous, e.Dst.ID) // a new life needs its own warning
			continue
		}
		// A known exit or a fresh application starts a new stay, even
		// when re-entry was within one tick. Refresh is not an exit. The
		// exit waits for the stay's last tick (lastTickMs, below).
		if m.ReactionMs != nil && e.SpellID == m.Spell.ID {
			switch e.Kind {
			case model.AuraRemoved:
				left[e.Dst.ID] = e.TimeMs
			case model.AuraApplied:
				delete(previous, e.Dst.ID)
				delete(left, e.Dst.ID)
			}
		}
		if exempt && e.SpellID == m.ExemptAura {
			switch e.Kind {
			case model.AuraApplied, model.AuraRefresh:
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
		if locks.locked(e.Dst.ID, e.TimeMs) || corpse[i] {
			continue
		}
		if at, ok := left[e.Dst.ID]; ok && e.TimeMs-at > lastTickMs {
			delete(previous, e.Dst.ID)
			delete(left, e.Dst.ID)
		}
		last, seen := previous[e.Dst.ID]
		previous[e.Dst.ID] = e.TimeMs
		if m.ReactionMs != nil && (!seen || e.TimeMs-last > *m.ReactionMs) {
			continue
		}
		if m.MinReactionMs != nil && e.TimeMs-last < *m.MinReactionMs {
			previous[e.Dst.ID] = last // still the same warning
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
		if m.OnePerSource {
			key := [2]string{e.Src.ID, e.Dst.ID}
			if charged[key] {
				continue
			}
			charged[key] = true
		}
		out[i] = true
	}
	return out
}

// CorpseHits is the corpse mask of avoidable damage: the lines on a player's
// corpse (Corpses, which ends at the effective revival of Revivals) that a
// RESURRECT line names him on before the corpse ends. A death with no later
// resurrection line marks nothing: the log may omit a self-resurrection (the
// carrier, reading Corpses, treats him as dead there). AvoidableHits and the
// death rule's avoidable attribution both read it.
func CorpseHits(events []model.Event) map[int]bool {
	out := map[int]bool{}
	for i, rez := range Corpses(events) {
		if rez {
			out[i] = true
		}
	}
	return out
}

// lockState tracks a mechanic's movement locks (LockAuras) per player and
// per aura id: removing one lock aura keeps the others.
type lockState struct {
	auras   []int64
	afterMs int64
	held    map[string]map[int64]bool // player -> lock auras currently held
	removed map[string]int64
}

func newLocks(m Mechanic, snapshot []model.Combatant) *lockState {
	l := &lockState{held: map[string]map[int64]bool{}, removed: map[string]int64{}}
	if len(m.LockAuras) != 0 && m.LockAfterMs != nil {
		l.auras, l.afterMs = m.LockAuras, *m.LockAfterMs
		for _, c := range snapshot {
			for _, id := range l.auras {
				if snapshotHolds(c, id) {
					l.hold(c.PlayerID, id) // locked at the pull
				}
			}
		}
	}
	return l
}

func (l *lockState) hold(player string, aura int64) {
	if l.held[player] == nil {
		l.held[player] = map[int64]bool{}
	}
	l.held[player][aura] = true
}

// snapshotHolds: the pull-start snapshot lists the aura on the player.
func snapshotHolds(c model.Combatant, aura int64) bool {
	for _, a := range c.Auras {
		if a.SpellID == aura {
			return true
		}
	}
	return false
}

// observe records a lock aura's application, refresh or removal; true when e
// is one. A REFRESH proves the lock is held even when its APPLY was not seen;
// one REMOVE ends that aura id (an APPLY and a REFRESH are the same aura).
func (l *lockState) observe(e model.Event) bool {
	if len(l.auras) == 0 || e.SpellID == 0 || !slices.Contains(l.auras, e.SpellID) {
		return false
	}
	switch e.Kind {
	case model.AuraApplied, model.AuraRefresh:
		l.hold(e.Dst.ID, e.SpellID)
	case model.AuraRemoved:
		delete(l.held[e.Dst.ID], e.SpellID)
		l.removed[e.Dst.ID] = e.TimeMs
	default:
		return false
	}
	return true
}

// locked: the player holds a lock aura, or lost one at most afterMs ago.
func (l *lockState) locked(id string, at int64) bool {
	if len(l.held[id]) > 0 {
		return true
	}
	r, ok := l.removed[id]
	return ok && at-r <= l.afterMs
}
