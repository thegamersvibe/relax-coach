package score

import (
	"bytes"
	"encoding/json"
	"math/big"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func preparation(f model.Fight, playerID, role string, reports []model.PrepReport, c cfg.Config) partResult {
	return withoutAbsent(prepMeasures(f, playerID, role, reports, c), usedRequired(f, playerID, role, c), c)
}

// withoutAbsent: enchants and "used" are read from the player's gear snapshot
// in this fight. When the log holds no readable one (trash pulls never have
// one; an unreadable enchant field or an empty aura list is the same), the
// measure is unmeasured and that costs the player no coverage: like a part
// with no configured measure, its weight leaves the denominator, of the part
// (its coverage is the measured weight over the weight left) and of the fight
// (only that share of the part's role weight is available). Points are
// unchanged. A measure the rules leave unconfigured keeps its weight, as any
// unconfigured measure in a built part does: both without a
// missing_prep_item penalty, enchants when the rules name no enchantable slot,
// and "used" when the player's card ticks nothing.
func withoutAbsent(p partResult, usedRequired bool, c cfg.Config) partResult {
	if _, ok := c.Scoring.CountPenalties["missing_prep_item"]; !ok {
		return p
	}
	weights := c.Scoring.MeasureWeights["preparation"]
	absent, total := integer(0), integer(0)
	for _, w := range weights {
		total = add(total, decimal(w))
	}
	if len(c.Enchants.EnchantableSlots) > 0 && p.Evidence.Counts["measured.enchants"] == 0 {
		absent = add(absent, decimal(c.Scoring.MeasureWeights["preparation"]["enchants"]))
	}
	if usedRequired && p.Evidence.Counts["measured.used"] == 0 {
		absent = add(absent, decimal(c.Scoring.MeasureWeights["preparation"]["used"]))
	}
	// The share is over the weights' actual total: the loader accepts a sum
	// of 100 within a small tolerance, and the share may not go below zero
	// nor the coverage above 100 (with none left the whole part leaves the
	// fight). The part's coverage is its measured weight over the weight
	// left, and the one-hundredth floor applies to that, not to the weight
	// before the absent measures left.
	left := sub(total, absent)
	p.share = div(left, total)
	p.coverage, p.Coverage, p.Tenths = integer(0), 0, model.Opt{}
	if p.measured == nil || left.Sign() <= 0 {
		return p
	}
	if exact := clamp(mul(div(p.measured, left), integer(100))); exact.Cmp(integer(1)) >= 0 {
		p.coverage = exact
		p.Coverage = floor(exact)
		p.Tenths = points(div(p.weighted, p.measured), c)
	}
	return p
}

// usedRequired: the player's card (the spec's own, else the role's) ticks at
// least one requirement, so the rules ask "used" of him.
func usedRequired(f model.Fight, playerID, role string, c cfg.Config) bool {
	card, ok := c.PrepCardFor(f.Specs[playerID], f.Classes[playerID], role)
	return ok && card.Ticked()
}

func prepMeasures(f model.Fight, playerID, role string, reports []model.PrepReport, c cfg.Config) partResult {
	// Model timestamps are the logger's wall clock parsed as UTC. Receipts
	// are server Unix seconds; remove the first event's east-of-UTC offset.
	var offset int64
	if len(f.Events) > 0 {
		offset = int64(f.Events[0].OffsetH) * int64(time.Hour/time.Millisecond)
	}
	endUTC := (f.EndMs - offset) / int64(time.Second/time.Millisecond)
	counts := map[string]int64{}
	measures := []measure{{"stock", nil}, {"bag_gear", nil}, {"used", used(f, playerID, role, counts, c)}, {"enchants", enchants(f, playerID, counts, c)}}
	if len(reports) == 0 {
		return makePart("preparation", measures, c.Scoring.MeasureWeights["preparation"], counts, c)
	}
	var chosen model.PrepReport
	found := false
	for _, r := range reports {
		if r.Stamped <= endUTC && (!found || r.Stamped > chosen.Stamped || r.Stamped == chosen.Stamped && prepTieAfter(r, chosen)) {
			chosen = r
			found = true
		}
	}
	if !found {
		return makePart("preparation", measures, c.Scoring.MeasureWeights["preparation"], counts, c)
	}
	counts["fight_end_utc_s"] = endUTC
	counts["prep_stamped_s"], counts["prep_sender_clock_s"] = chosen.Stamped, chosen.SenderClock
	readable := false
	for _, r := range reports {
		if r.Stamped > endUTC {
			continue
		}
		if r.ConsumablesUnreadable {
			continue
		}
		readable = true
		// Maximum reported stock per category avoids counting the same bag twice.
		bags := map[string]int64{}
		for _, item := range r.Consumables {
			if item.Count > 0 {
				bags[item.Category] += item.Count
			}
		}
		for _, category := range []string{"potion", "food", "flask", "elixir"} {
			key := category + "_count"
			counts[key] = max(counts[key], bags[category])
		}
	}
	if readable {
		value := int64(0)
		if counts["potion_count"] > 0 {
			value += 50
		}
		if counts["food_count"] > 0 {
			value += 50
		}
		measures[0].value = integer(value)
	}
	if chosen.GearChecked && !chosen.GearUnreadable {
		skipped := map[int64]bool{}
		for _, slot := range chosen.NotScored {
			skipped[slot] = true
		}
		slots := map[int64]bool{}
		for _, row := range chosen.BetterGear {
			if !skipped[row.Slot] {
				slots[row.Slot] = true
			}
		}
		counts["better_gear_slots"] = int64(len(slots))
		counts["not_scored_slots"] = int64(len(skipped))
		if penalty, ok := c.Scoring.CountPenalties["better_item_in_bags"]; ok {
			measures[1].value = clamp(sub(decimal(c.Scoring.CountStartScore), mul(integer(int64(len(slots))), decimal(penalty))))
		}
	}
	return makePart("preparation", measures, c.Scoring.MeasureWeights["preparation"], counts, c)
}

// Clocks establish recency; an exact clock tie uses the bytewise JSON of the
// full report as a stable key, not slice arrival order. PrepReport has no maps,
// floats or unsupported JSON values, so marshaling cannot fail.
func prepTieAfter(a, b model.PrepReport) bool {
	if a.SenderClock != b.SenderClock {
		return a.SenderClock > b.SenderClock
	}
	ak, _ := json.Marshal(a)
	bk, _ := json.Marshal(b)
	return bytes.Compare(ak, bk) > 0
}

// enchants scores the worn slots the rules require an enchant on, from the
// player's first gear snapshot in this fight. Each one missing costs
// count_penalties.missing_prep_item. No readable snapshot, or no such penalty
// in the rules, leaves the measure unmeasured; it is never scored as zero.
func enchants(f model.Fight, playerID string, counts map[string]int64, c cfg.Config) *big.Rat {
	penalty, ok := c.Scoring.CountPenalties["missing_prep_item"]
	if !ok {
		return nil
	}
	for _, snapshot := range f.Combatants {
		if snapshot.PlayerID != playerID {
			continue
		}
		check := c.EnchantRules().Check(snapshot)
		if !check.Measured {
			return nil
		}
		counts["enchant_slots_checked"] = int64(len(check.Required))
		counts["enchant_slots_missing"] = int64(len(check.Missing))
		for _, slot := range check.Missing {
			counts["enchant_missing."+slot] = 1
		}
		return clamp(sub(decimal(c.Scoring.CountStartScore), mul(integer(int64(len(check.Missing))), decimal(penalty))))
	}
	return nil
}

// used scores the consumables the player's card requires at the pull: the spec's
// own card, else the fight role's. Evidence is the player's first snapshot in
// the fight (its aura list and the main hand's temporary enchant), catalogue
// buffs still open at pull, and applications through the end. Events after the
// end do not count. Each unmet requirement costs
// count_penalties.missing_prep_item. No card, a card with nothing ticked, no
// snapshot or an empty aura list leaves it unmeasured; it is never zero.
func used(f model.Fight, playerID, role string, counts map[string]int64, c cfg.Config) *big.Rat {
	penalty, ok := c.Scoring.CountPenalties["missing_prep_item"]
	if !ok {
		return nil
	}
	card, ok := c.PrepCardFor(f.Specs[playerID], f.Classes[playerID], role)
	if !ok || !card.Ticked() {
		return nil
	}
	for _, snapshot := range f.Combatants {
		if snapshot.PlayerID != playerID {
			continue
		}
		// Keep prior evidence out of Events and the raw combatant snapshot.
		applied := append([]int64(nil), f.PrepAuras[playerID]...)
		for _, e := range f.Events {
			if e.Kind == model.AuraApplied && e.Dst.ID == playerID && e.TimeMs >= f.StartMs && e.TimeMs <= f.EndMs {
				applied = append(applied, e.SpellID)
			}
		}
		check := c.CheckPrep(card, snapshot, applied)
		if !check.Measured {
			return nil
		}
		counts["prep_items_required"] = int64(len(check.Required))
		counts["prep_items_met"] = int64(len(check.Required) - len(check.Missing))
		counts["prep_items_missing"] = int64(len(check.Missing))
		for _, name := range check.Missing {
			counts["prep_missing."+name] = 1
		}
		return clamp(sub(decimal(c.Scoring.CountStartScore), mul(integer(int64(len(check.Missing))), decimal(penalty))))
	}
	return nil
}
