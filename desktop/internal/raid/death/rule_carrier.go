package death

import (
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// carrier judges a killing blow from a carrier mechanic's damage ids, inside
// the avoidable rule's order: on the aura holder it is unavoidable; on anyone
// else it is owned by the one carrier charged for that hit, once the carrier's
// grace has passed. Within the grace, or with no single carrier, it decides
// nothing and later rules judge the death.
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
		if m.Charge != cfg.ChargeCarrier || !slices.Contains(m.CarrierSpellIDs, killing.SpellID) || (len(m.Roles) != 0 && !slices.Contains(m.Roles, c.view.f.Roles[c.victim.ID])) {
			continue
		}
		var last *cfg.CarrierHit
		hits := cfg.CarrierHits(c.view.events[:c.end+1], m, players, c.view.f.Owners, c.view.f.Combatants)
		for i := range hits {
			e := c.view.events[hits[i].Index]
			if hits[i].Victim == c.victim.ID && e.SpellID == killing.SpellID && e.TimeMs == killing.TimeMs && e.Src.ID == killing.Src.ID {
				last = &hits[i]
			}
		}
		switch {
		case last == nil:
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
