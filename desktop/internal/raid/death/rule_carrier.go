package death

import (
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// carrier judges a killing blow from a carrier mechanic's damage ids, inside
// the avoidable rule's order: on the aura holder it is unavoidable; on anyone
// else it is owned by the one carrier charged for that hit, once GraceMs has
// passed since his application (a hit at exactly GraceMs is his), even past
// the per-application cap (the cap limits splash points, not the death).
// Earlier, or with no single carrier, it decides nothing and later rules
// judge the death. The mechanic's roles name who can be charged: the
// carrier's role (the holder's own for his own pulse), as in the score's
// splash count; the victim's role does not matter.
func carrier(c *context) verdict {
	killing, _ := candidates(c)
	if killing == nil || killing.Src.ID == "" {
		return verdict{}
	}
	players := map[string]bool{}
	for id := range c.view.players {
		players[id] = true
	}
	for _, m := range c.mechanics {
		if m.Charge != cfg.ChargeCarrier || !slices.Contains(m.CarrierSpellIDs, killing.SpellID) {
			continue
		}
		var last *cfg.CarrierHit
		// The whole fight, as the score reads it: a resurrection contradicted
		// only after this death still leaves the carrier a corpse (cfg.Corpses).
		hits := cfg.CarrierHits(c.view.events, m, players, c.view.f.Owners, c.view.f.Combatants)
		for i := range hits {
			if hits[i].Index > c.end {
				break
			}
			e := c.view.events[hits[i].Index]
			if hits[i].Victim == c.victim.ID && e.SpellID == killing.SpellID && e.TimeMs == killing.TimeMs && e.Src.ID == killing.Src.ID {
				last = &hits[i]
			}
		}
		if last == nil {
			continue
		}
		who := last.Carrier
		if last.Own {
			who = c.victim.ID
		}
		if len(m.Roles) != 0 && !slices.Contains(m.Roles, c.view.f.Roles[who]) {
			continue
		}
		switch {
		case last.Own:
			return verdict{cause: Unavoidable, owner: model.OwnerNobody}
		case last.Carrier != "" && last.AfterGrace:
			if p, ok := c.view.players[last.Carrier]; ok {
				return verdict{cause: Avoidable, owner: model.OwnerPlayer, owners: []string{p.Name}}
			}
		}
	}
	return verdict{}
}
