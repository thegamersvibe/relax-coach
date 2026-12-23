package death

import (
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func init() { Register(6, unhealed) }

func healthSample(e model.Event, id string) bool {
	return e.InfoUnit == id && e.HPMax.Present && e.HPMax.V > 0
}

// corpseUntil is the first line at which the victim is no longer a corpse of
// his previous death: his revival there (c.view.revive, cfg.Revivals), else
// the line after his death (a resurrection the log contradicts and never
// accepts: as cfg.Corpses he is a corpse through his death line). As
// cfg.CorpseHits, nothing is a corpse line without a previous death or with
// no RESURRECT line naming him before the corpse ends.
func corpseUntil(c *context) int {
	id, prev := c.victim.ID, -1
	for i := c.end - 1; i >= 0; i-- {
		if c.view.events[i].Dst.ID == id && c.view.events[i].IsDeath() {
			prev = i
			break
		}
	}
	if prev < 0 {
		return c.start
	}
	rez := false
	for i := prev + 1; i < c.end; i++ {
		if slices.Contains(c.view.revive[i], id) {
			return i
		}
		e := c.view.events[i]
		rez = rez || e.Dst.ID == id && e.Kind == model.Resurrect
	}
	if rez {
		return c.end + 1
	}
	return c.start
}

// unhealed reads the victim's lines of the window (absolute positions) but
// never his corpse: damage on it (c.view.corpse, cfg.CorpseHits, as the
// avoidable rule) starts no run, and a health sample before his revival is
// neither a full-health reading nor a sample.
func unhealed(c *context) verdict {
	latestFull, samples := -1, 0
	alive := corpseUntil(c)
	for i := c.start; i <= c.end; i++ {
		e := c.view.events[i]
		if !healthSample(e, c.victim.ID) || i < alive {
			continue
		}
		samples++
		if e.HP.Present && float64(e.HP.V) >= float64(e.HPMax.V)*c.params.FullHealthFraction {
			latestFull = i
		}
	}
	start := -1
	for i := c.start; i <= c.end; i++ {
		e := c.view.events[i]
		if i > latestFull && damage(e) && e.Dst.ID == c.victim.ID && !c.view.corpse[i] {
			start = i
			break
		}
	}
	if start < 0 || c.at-c.view.events[start].TimeMs < c.params.UnhealedMinMs {
		return verdict{}
	}
	from := c.view.events[start].TimeMs
	for i := c.start; i <= c.end; i++ {
		e := c.view.events[i]
		if e.TimeMs < from || e.Dst.ID != c.victim.ID || c.view.corpse[i] { // no protection of a corpse (cfg.CorpseHits)
			continue
		}
		if e.Kind == model.Heal && effective(e) > 0 || e.Kind == model.Absorb && nonnegative(e.Amount) > 0 || damage(e) && nonnegative(e.Absorbed) > 0 {
			return verdict{}
		}
	}
	whole := false
	var owners []string
	for _, id := range c.view.ids {
		if c.view.f.Roles[id] != "healer" {
			continue
		}
		if c.aliveThroughout(id, from, c.at) {
			whole = true
		}
		if c.alive(id, c.at) {
			owners = append(owners, c.view.players[id].Name)
		}
	}
	if !whole {
		return verdict{}
	}
	v := verdict{cause: Unhealed, owner: model.OwnerHealers, owners: owners, low: samples < c.params.MinHealthSamples}
	// Scoring 1.10.5: the rescue test (rescuers) picks the owners; none
	// eligible makes a team incident (owner nobody, a note, no points).
	if c.params.RescueReactionMs != nil && c.params.HealRangeYd != nil && c.params.RescuePositionMs != nil {
		v.owners, v.note = rescuers(c, start)
		if len(v.owners) == 0 {
			v.owner, v.owners = model.OwnerNobody, nil
		}
	}
	return v
}
