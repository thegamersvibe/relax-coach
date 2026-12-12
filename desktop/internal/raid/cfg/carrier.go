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
// players are the fight's player ids; owners maps pets to their owners. A hit
// on a non-holder is charged to its source when the source holds the aura,
// otherwise to the only holder; with several holders and no holding source
// nobody is charged (benefit of the doubt). A holder still counts for LingerMs
// after the aura's removal.
func CarrierHits(events []model.Event, m Mechanic, players map[string]bool, owners map[string]string) []CarrierHit {
	if m.Charge != ChargeCarrier || m.CarrierAura <= 0 || len(m.CarrierSpellIDs) == 0 || m.GraceMs == nil || m.LingerMs == nil {
		return nil
	}
	held := map[string]*application{}
	var order []string // holders in first-application order, for stable iteration
	var out []CarrierHit
	for i, e := range events {
		if e.SpellID == m.CarrierAura && players[e.Dst.ID] {
			switch e.Kind {
			case model.AuraApplied:
				if held[e.Dst.ID] == nil {
					order = append(order, e.Dst.ID)
				}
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
		if holding(e.Dst.ID) {
			h.Own = true
			out = append(out, h)
			continue
		}
		src := e.Src.ID
		if o := owners[src]; o != "" {
			src = o
		}
		if holding(src) {
			h.Carrier = src
		} else {
			for _, id := range order {
				if !holding(id) {
					continue
				}
				if h.Carrier != "" {
					h.Carrier = ""
					break
				}
				h.Carrier = id
			}
		}
		if h.Carrier != "" {
			a := held[h.Carrier]
			h.AfterGrace = e.TimeMs-a.appliedMs >= *m.GraceMs
			h.Charged = h.AfterGrace && (m.MaxChargePerApplication == nil || a.charges < *m.MaxChargePerApplication)
			if h.Charged {
				a.charges++
			}
		}
		out = append(out, h)
	}
	return out
}
