package cfg

import (
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// CarrierHit is one landed (non-melee) hit of a carrier mechanic's damage ids on a fight
// player. Index is the event's position in the events given to CarrierHits.
type CarrierHit struct {
	Index   int
	Victim  string // player id
	Own     bool   // the victim holds the aura: the carrier's own hit, free
	Carrier string // the one player charged; "" when own, unheld or ambiguous
	// AfterGrace: the hit landed at least GraceMs after the carrier's
	// application. Charged: AfterGrace and within the application's cap.
	AfterGrace, Charged bool
}

type application struct {
	appliedMs, removedMs int64 // removedMs < 0 while held
	charges              int64
}

// CarrierHits lives in cfg because both death (ownership) and score (the
// splash count) read it, and neither may import the other.
//
// CarrierHits walks events in the given (log) order for one carrier mechanic.
// players are the fight's player ids; owners maps pets to their owners. The
// hit's own source decides: a hit is charged to its source (a pet's owner)
// when that source holds the aura and is not the victim; a holder's hit on
// himself, or a hit on a holder with no other holding source, is his own and
// free. A hit whose source does not hold the aura (absent, another player, an
// unowned pet or unit) is charged to nobody: there is no fallback to another
// holder. A holder still counts for LingerMs after the aura's removal, but
// not after his death. Nothing is charged while the carrier or the victim is
// movement-locked (LockAuras, held from an APPLY, a REFRESH or the pull-start
// snapshot), nor for a hit on a victim who is already dead (until he comes
// alive again by Revivals): such a hit names no carrier and uses none of the cap.
func CarrierHits(events []model.Event, m Mechanic, players map[string]bool, owners map[string]string, snapshot []model.Combatant) []CarrierHit {
	if m.Charge != ChargeCarrier || m.CarrierAura <= 0 || len(m.CarrierSpellIDs) == 0 || m.GraceMs == nil || m.LingerMs == nil {
		return nil
	}
	held := map[string]*application{}
	locks := newLocks(m, snapshot)
	dead := map[string]bool{}
	revive := Revivals(events) // a contradicted resurrection revives at his first positive sample
	var out []CarrierHit
	for i, e := range events {
		for _, id := range revive[i] {
			dead[id] = false
		}
		if locks.observe(e) {
			continue
		}
		if e.IsDeath() {
			delete(held, e.Dst.ID) // a dead carrier pulses no more
			dead[e.Dst.ID] = true
			continue
		}
		if e.SpellID == m.CarrierAura && players[e.Dst.ID] {
			switch e.Kind {
			case model.AuraApplied:
				held[e.Dst.ID] = &application{appliedMs: e.TimeMs, removedMs: -1}
			case model.AuraRemoved:
				if a := held[e.Dst.ID]; a != nil && a.removedMs < 0 {
					a.removedMs = e.TimeMs
				}
			}
			continue
		}
		if !(e.Kind == model.Damage && e.Stream != model.SwingSource) || !players[e.Dst.ID] || !slices.Contains(m.CarrierSpellIDs, e.SpellID) {
			continue
		}
		holding := func(id string) bool {
			a := held[id]
			return a != nil && a.appliedMs <= e.TimeMs && (a.removedMs < 0 || e.TimeMs-a.removedMs <= *m.LingerMs)
		}
		h := CarrierHit{Index: i, Victim: e.Dst.ID}
		src := e.Src.ID
		if o := owners[src]; o != "" {
			src = o
		}
		switch {
		case src != "" && src != e.Dst.ID && players[src] && holding(src):
			h.Carrier = src
		case holding(e.Dst.ID):
			h.Own = true
			out = append(out, h)
			continue
		}
		if dead[e.Dst.ID] {
			h.Carrier = "" // a pulse on a corpse is nobody's charge
		}
		if h.Carrier != "" && !locks.locked(h.Carrier, e.TimeMs) && !locks.locked(e.Dst.ID, e.TimeMs) {
			a := held[h.Carrier]
			h.AfterGrace = e.TimeMs-a.appliedMs >= *m.GraceMs
			h.Charged = h.AfterGrace && (m.MaxChargePerApplication == nil || a.charges < *m.MaxChargePerApplication)
			if h.Charged {
				a.charges++
			}
		} else {
			h.Carrier = ""
		}
		out = append(out, h)
	}
	return out
}
