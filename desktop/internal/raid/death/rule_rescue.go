package death

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func gcd(ms *int64) int64 {
	if ms == nil {
		return 0
	}
	return *ms
}

// rescuers is the unhealed charge's rescue test (scoring 1.10.5). start is
// the run's first damage line (absolute index). The rescue window opens at
// tSafe (safeTime). A window shorter than gcd_ms + rescue_reaction_ms
// charges nobody ("no rescue window"). Otherwise a healer is charged only if
// he was alive throughout [tSafe, death], never sampled at 0 health in it,
// within heal_range_yd of the victim (each one's latest position in the 3 s
// before the death; a missing one is "range unknown") and not busy (busy).
func rescuers(c *context, start int) ([]string, string) {
	tSafe, ok := safeTime(c, start)
	if !ok || c.at-tSafe < c.gcdMs+*c.params.RescueReactionMs {
		return nil, "no rescue window"
	}
	var owners []string
	unknown := false
	victimAt, victimSeen := position(c, c.victim.ID)
	reach := *c.params.HealRangeYd * 100 // positions are 1/100 yard
	for _, id := range c.view.ids {
		if c.view.f.Roles[id] != "healer" || !c.aliveThroughout(id, tSafe, c.at) || zeroHealth(c, id, tSafe) || busy(c, id, tSafe) {
			continue
		}
		at, seen := position(c, id)
		if !seen || !victimSeen {
			unknown = true
			continue
		}
		dx, dy := at[0]-victimAt[0], at[1]-victimAt[1]
		if dx*dx+dy*dy <= reach*reach {
			owners = append(owners, c.view.players[id].Name)
		}
	}
	switch {
	case len(owners) > 0:
		return owners, ""
	case unknown:
		return nil, "range unknown"
	}
	return nil, "no healer able to rescue"
}

// safeTime is the earliest of the run's damage lines on the victim (from
// start to the death) after which the raw damage still to come, overkill
// included, stayed below his max health (the latest health sample's): a
// heal to full from then on would have kept him up. No max health read: no
// window.
func safeTime(c *context, start int) (int64, bool) {
	var hpMax int64
	for i := c.start; i <= c.end; i++ {
		if e := c.view.events[i]; healthSample(e, c.victim.ID) {
			hpMax = e.HPMax.V
		}
	}
	if hpMax <= 0 {
		return 0, false
	}
	var after int64
	tSafe, found := int64(0), false
	for i := c.end; i >= start; i-- {
		e := c.view.events[i]
		if !damage(e) || e.Dst.ID != c.victim.ID || c.view.corpse[i] {
			continue
		}
		if after >= hpMax {
			break
		}
		tSafe, found = e.TimeMs, true
		after += nonnegative(e.Amount)
	}
	return tSafe, found
}

// zeroHealth: a health sample of his at 0 or less from `from` to the death
// (the post-lethal casting state).
func zeroHealth(c *context, id string, from int64) bool {
	for i := c.start; i <= c.end; i++ {
		e := c.view.events[i]
		if e.TimeMs >= from && healthSample(e, id) && e.HP.Present && e.HP.V <= 0 {
			return true
		}
	}
	return false
}

// busy: a resurrection he cast from `from` to the death, or triage that
// left him no free stretch of gcd_ms + rescue_reaction_ms in [from, death]:
// triage is an effective heal of his on another player whose latest health
// sample before it read at most half his max health. One triage heal in a
// long window leaves him time to answer this death too.
func busy(c *context, id string, from int64) bool {
	need := c.gcdMs + *c.params.RescueReactionMs
	last := map[string]model.Event{}
	free, prev := false, from
	for i := c.start; i <= c.end; i++ {
		e := c.view.events[i]
		// The heal is tested against the sample before it; its own advanced
		// block (the post-heal health) only updates the record afterwards,
		// the ordering the low_health measure uses (D11).
		if e.TimeMs >= from && e.Src.ID == id {
			if e.Kind == model.Resurrect {
				return true
			}
			if e.Kind == model.Heal && effective(e) > 0 && e.Dst.ID != c.victim.ID {
				if s, ok := last[e.Dst.ID]; ok && s.HP.Present && 2*s.HP.V <= s.HPMax.V {
					free = free || e.TimeMs-prev >= need
					prev = e.TimeMs
				}
			}
		}
		if e.InfoUnit != "" && healthSample(e, e.InfoUnit) {
			last[e.InfoUnit] = e
		}
	}
	return !free && c.at-prev < need
}

// position is the unit's latest X/Y in the rescue_position_ms before the
// death.
func position(c *context, id string) ([2]int64, bool) {
	var at [2]int64
	seen := false
	for i := c.start; i <= c.end; i++ {
		e := c.view.events[i]
		if e.InfoUnit == id && e.X.Present && e.Y.Present && e.TimeMs >= c.at-*c.params.RescuePositionMs {
			at, seen = [2]int64{e.X.V, e.Y.V}, true
		}
	}
	return at, seen
}
