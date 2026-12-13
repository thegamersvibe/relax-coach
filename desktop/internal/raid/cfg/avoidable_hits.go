package cfg

import (
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// AvoidableHits returns the indices of the events that are admitted hits of
// one avoidable per-spell mechanic: landed, sourced (never environmental),
// non-melee damage of its spell id that passes ReactionMs (and
// MinReactionMs), the exempt aura and the movement locks. Death (ownership)
// and score (avoidable damage) both read it. An aura (exempt or lock) is held
// from an APPLY or a REFRESH, or from the fight's pull-start snapshot
// (snapshot: the fight's COMBATANT_INFO), until its REMOVE. A hit on a
// corpse (after the player's death and before he comes alive again by
// Revivals) is neither admitted nor warning history: a death ends a stay. A
// hit after a death with no later resurrection line keeps the earlier
// reading (the log may omit a self-resurrection).
func AvoidableHits(events []model.Event, m Mechanic, snapshot []model.Combatant) map[int]bool {
	out := map[int]bool{}
	if !m.Avoidable || m.Spell.ID <= 0 {
		return out
	}
	exempt := m.ExemptAura > 0 && m.ExemptAfterMs != nil
	previous := map[string]int64{} // player -> last hit of the spell in this stay
	held := map[string]bool{}
	removed := map[string]int64{}
	corpse := corpseHits(events)
	if exempt {
		for _, c := range snapshot {
			if snapshotHolds(c, m.ExemptAura) {
				held[c.PlayerID] = true // held at the pull
			}
		}
	}
	locks := newLocks(m, snapshot)
	for i, e := range events {
		if locks.observe(e) {
			delete(previous, e.Dst.ID) // a lock ends the stay either way
			continue
		}
		if e.IsDeath() {
			delete(previous, e.Dst.ID) // a new life needs its own warning
			continue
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
		out[i] = true
	}
	return out
}

// corpseHits: the damage lines on a player between his death and the line
// where he comes alive again (Revivals: a resurrection his next health sample
// contradicts revives him only at his first positive sample). A death with no
// later resurrection line marks nothing. A resurrection line that is
// contradicted and never accepted still marks the hits up to that line.
func corpseHits(events []model.Event) map[int]bool {
	out := map[int]bool{}
	revive := Revivals(events)
	died := map[string]int{}    // player -> index of his death, not revived yet
	rezLine := map[string]int{} // player -> his last resurrection line since that death
	mark := func(id string, to int) {
		for j := died[id] + 1; j < to; j++ {
			if events[j].Kind == model.Damage && events[j].Dst.ID == id {
				out[j] = true
			}
		}
	}
	for i, e := range events {
		for _, id := range revive[i] {
			if _, ok := died[id]; ok {
				mark(id, i)
				delete(died, id)
				delete(rezLine, id)
			}
		}
		switch {
		case e.IsDeath():
			if r, ok := rezLine[e.Dst.ID]; ok {
				mark(e.Dst.ID, r)
				delete(rezLine, e.Dst.ID)
			}
			died[e.Dst.ID] = i
		case e.Kind == model.Resurrect:
			if _, ok := died[e.Dst.ID]; ok {
				rezLine[e.Dst.ID] = i
			}
		}
	}
	for id, r := range rezLine {
		mark(id, r)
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
