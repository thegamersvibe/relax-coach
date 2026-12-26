package score

import (
	"maps"
	"math/big"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// roleDispelPoints scales the unrounded share, not the displayed tenths.
// The shipped rules need no override. Zero values mean use the defaults.
func roleDispelPoints(done int64, share *big.Rat, h cfg.Healer) *big.Rat {
	factor, limit := h.RoleDispelFactor, h.RoleDispelCap
	if !(factor > 0) {
		factor = 2
	}
	if !(limit > 0 && limit <= 100) {
		limit = 100
	}
	value := fairShare(mul(integer(done), decimal(factor)), share)
	if cap := decimal(limit); value.Cmp(cap) > 0 {
		return cap
	}
	return value
}

// roleUtility preserves raw evidence for every role. Only a needed removal
// can earn points; interrupts and raw dispel counts are not measures.
func roleUtility(f model.Fight, v *playerView, c cfg.Config) partResult {
	counts := map[string]int64{"interrupts": 0, "dispels": 0}
	for _, e := range f.Events {
		if owner(f, e.Src.ID) != v.actor.ID {
			continue
		}
		switch e.Kind {
		case model.Interrupt:
			counts["interrupts"]++
		case model.Dispel:
			counts["dispels"]++
		}
	}
	return makePart("utility", nil, c.Scoring.MeasureWeights["utility"], counts, c)
}

// The healer path also needs power and resurrection events. For the other
// roles, sort only the relevant subset and reuse it for the whole roster.
func roleDispelEvents(f model.Fight, c cfg.Config) []model.Event {
	if f.Partial || slices.Contains(c.Scoring.Healer.UtilityOff, "dispels") {
		return nil
	}
	var events []model.Event
	for _, e := range f.Events {
		if e.AuraType == "DEBUFF" && (e.Kind == model.Dispel || e.Kind == model.AuraApplied || e.Kind == model.AuraRemoved) {
			events = append(events, e)
		}
	}
	return ordered(events)
}

func withRoleUtility(f model.Fight, events []model.Event, v *playerView, all map[string]*playerView, parts []partResult, i int, c cfg.Config) []partResult {
	base := &parts[i].Evidence
	if slices.Contains(c.Scoring.Healer.UtilityOff, "dispels") {
		base.Counts["utility_off.dispels"] = 1
		base.Text = utilityOffText([]string{"dispels"})
		return parts
	}
	if len(events) == 0 || len(c.Healers.ClassTypes[f.Classes[v.actor.ID]]) == 0 {
		return parts
	}
	value := dispels(f, events, f.StartMs+duration(f).V, v, all, c, base.Counts)
	if value == nil || base.Counts["dispels_done"] == 0 {
		return parts
	}
	built := makePart("utility", []measure{{"dispels", value}}, map[string]float64{"dispels": 100}, maps.Clone(base.Counts), c)
	return (&utilityChoice{base: parts[i], built: built}).apply(parts, i, partWeights(v.role, c), c)
}

// Reuse the exact candidate retained on a W3 tank row. If it was dropped,
// the sole measure's tenths are also the part's tenths. Do not retain any
// events across the night just to rerun the add-only check.
func recheckTankUtility(parts []partResult, c cfg.Config) []partResult {
	for i, p := range parts {
		if p.Name != "utility" || p.Evidence.Counts["measured.dispels"] != 1 {
			continue
		}
		counts := maps.Clone(p.Evidence.Counts)
		delete(counts, "utility_not_counted.lowered")
		parts[i] = makePart("utility", nil, c.Scoring.MeasureWeights["utility"], counts, c)
		if !p.Tenths.Present {
			value := div(integer(counts["points_tenths.dispels"]), integer(10))
			p = makePart("utility", []measure{{"dispels", value}}, map[string]float64{"dispels": 100}, maps.Clone(counts), c)
		}
		return (&utilityChoice{base: parts[i], built: p}).apply(parts, i, partWeights("tank", c), c)
	}
	return parts
}
