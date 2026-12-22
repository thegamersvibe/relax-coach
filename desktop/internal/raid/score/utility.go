package score

import (
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Healer Utility (scoring 1.10.5 section 4): dispels, mana and battle_rez,
// each opportunity based and capped at a fair share (100 x min(1, done /
// opportunity)). A measure with no opportunity is absent, never 0 and never
// a free 100. The part can only add: see withHealerUtility.

func aliveAt(v *playerView, t int64) bool {
	for _, s := range v.alive {
		if t >= s.start && t <= s.end {
			return true
		}
	}
	return false
}

func fairShare(done, opportunity *big.Rat) *big.Rat {
	r := div(done, opportunity)
	if r.Cmp(integer(1)) > 0 {
		r = integer(1)
	}
	return mul(r, integer(100))
}

// healerUtility returns the healer's Utility measures and their evidence.
func healerUtility(f model.Fight, v *playerView, all map[string]*playerView, c cfg.Config) ([]measure, map[string]int64) {
	counts := map[string]int64{}
	events := ordered(f.Events)
	end := f.StartMs + max(int64(0), duration(f).V)
	me, class := v.actor.ID, f.Classes[v.actor.ID]
	var out []measure
	off := c.Scoring.Healer.UtilityOff
	for _, m := range off {
		counts["utility_off."+m] = 1
	}
	// A measure switched off by officers is not read at all: excluded,
	// never 0 or 100, and no evidence of it.
	for _, m := range []struct {
		name string
		read func() *big.Rat
	}{
		{"dispels", func() *big.Rat { return dispels(f, events, end, v, all, c, counts) }},
		{"mana", func() *big.Rat { return manaCooldowns(f, events, end, me, class, v, all, c, counts) }},
		{"battle_rez", func() *big.Rat { return battleRez(f, events, end, me, class, v, all, c, counts) }},
	} {
		if slices.Contains(off, m.name) {
			continue
		}
		if r := m.read(); r != nil {
			out = append(out, measure{m.name, r})
		}
	}
	return out, counts
}

// utilityOffText names the Utility measures officers switched off.
func utilityOffText(off []string) string {
	names := map[string]string{"dispels": "Dispels", "mana": "Mana cooldowns", "battle_rez": "Battle rez"}
	var out []string
	for _, m := range []string{"dispels", "mana", "battle_rez"} {
		if slices.Contains(off, m) {
			out = append(out, names[m])
		}
	}
	if len(out) == 0 {
		return ""
	}
	text := strings.Join(out, ", ")
	if len(out) == 3 {
		text = "Utility"
	} else if len(out) > 1 {
		text = strings.ToUpper(text[:1]) + strings.ToLower(text[1:])
	}
	return text + " turned off by officers."
}

func dispels(f model.Fight, events []model.Event, end int64, v *playerView, all map[string]*playerView, c cfg.Config, counts map[string]int64) *big.Rat {
	return dispelMeasure(f, events, end, v, all, c, counts, false)
}

// healerProof restricts type inference and the sample gate to what the
// healers faced without the helpers. First claims still belong to whoever
// removed the debuff; a later dose never earns credit in either reading.
func dispelMeasure(f model.Fight, events []model.Event, end int64, v *playerView, all map[string]*playerView, c cfg.Config, counts map[string]int64, healerProof bool) *big.Rat {
	h := c.Healers
	rule, _ := c.Encounter(f.EncounterID)
	// An aura's type is learned from removals in this pull, only when the
	// removing spells pin it to a single type.
	types := map[int64][]string{}
	for _, e := range events {
		if e.Kind != model.Dispel || e.AuraType != "DEBUFF" || !e.ExtraSpellID.Present ||
			e.TimeMs < f.StartMs || e.TimeMs > end || all[e.Dst.ID] == nil || all[owner(f, e.Src.ID)] == nil {
			continue
		}
		if healerProof && all[owner(f, e.Src.ID)].role != "healer" {
			continue
		}
		spell := h.DispelTypes(e.SpellID)
		if spell == nil {
			continue
		}
		aura := e.ExtraSpellID.V
		if known, ok := types[aura]; ok {
			types[aura] = slices.DeleteFunc(slices.Clone(known), func(t string) bool { return !slices.Contains(spell, t) })
		} else {
			types[aura] = slices.Clone(spell)
		}
	}
	type key struct {
		dst  string
		aura int64
	}
	open := map[key]int{} // the open application of an aura on a player
	// The log writes SPELL_AURA_REMOVED before SPELL_DISPEL, at the same
	// millisecond: a dispel still claims an application removed then.
	type ended struct {
		app int
		at  int64
	}
	closed := map[key]ended{}
	offSeen := map[int64]bool{} // debuffs officers switched off, seen this pull
	credited := map[int]bool{}
	// Keep the exact share at application time: eligibility may change
	// between application and removal. Forgive that share only once.
	shares := map[int]*big.Rat{}
	opportunity, forgiven, done, apps := integer(0), integer(0), int64(0), 0
	for _, e := range events {
		if e.TimeMs < f.StartMs || e.TimeMs > end {
			continue
		}
		switch {
		// From a hostile source, or logged as the player's own aura (a
		// mechanic like a spreading disease is written source = target); a
		// debuff one player puts on another is not an opportunity.
		case e.Kind == model.AuraApplied && e.AuraType == "DEBUFF" && all[e.Dst.ID] != nil && (all[owner(f, e.Src.ID)] == nil || e.Src.ID == e.Dst.ID):
			if slices.Contains(c.Scoring.Healer.DispelOffAuras, e.SpellID) {
				offSeen[e.SpellID] = true
				continue
			}
			k := key{e.Dst.ID, e.SpellID}
			t := types[e.SpellID]
			if len(t) != 1 {
				delete(open, k)
				continue
			}
			apps++
			open[k] = apps
			eligible, mine := 0, false
			for id, p := range all {
				if (p.role == "healer" || p == v) && slices.Contains(h.ClassTypes[f.Classes[id]], t[0]) && aliveAt(p, e.TimeMs) {
					eligible++
					mine = mine || p == v
				}
			}
			if mine {
				shares[apps] = div(integer(1), integer(int64(eligible)))
				opportunity = add(opportunity, shares[apps])
			}
		// Every roster member's removal claims the application (the first in
		// log order owns it, D13); only this healer's claims are his credit.
		case e.Kind == model.Dispel && e.AuraType == "DEBUFF" && e.ExtraSpellID.Present && all[owner(f, e.Src.ID)] != nil:
			k := key{e.Dst.ID, e.ExtraSpellID.V}
			app, ok := open[k]
			if end, gone := closed[k]; !ok && gone && end.at == e.TimeMs {
				app, ok = end.app, true
			}
			if ok && !credited[app] {
				credited[app] = true
				claimant := all[owner(f, e.Src.ID)]
				// A removal the encounter gives no credit for still claims.
				if claimant == v && shares[app] != nil && !dispelCreditOff(rule, e) {
					done++
				}
				if v.role == "healer" && claimant.role != "healer" && shares[app] != nil {
					forgiven = add(forgiven, shares[app])
				}
			}
		case e.Kind == model.AuraRemoved && e.AuraType == "DEBUFF":
			k := key{e.Dst.ID, e.SpellID}
			if app, ok := open[k]; ok {
				closed[k] = ended{app, e.TimeMs}
			}
			delete(open, k)
		}
	}
	counts["dispels_done"] = done
	for aura := range offSeen {
		counts[fmt.Sprintf("dispel_off_aura.%d", aura)] = 1 // named in the Why (D9)
	}
	if len(offSeen) > 0 {
		counts["dispel_auras_off"] = int64(len(offSeen))
	}
	// The minimum is a sample-size gate. Keep the original exposure for
	// that gate so a helper cannot erase a qualified healer's lift. Only
	// the remaining opportunities set the score, and zero never scores.
	sample := opportunity
	if forgiven.Sign() > 0 {
		counts["dispel_forgiven_hundredths"] = round(mul(forgiven, integer(100)))
		opportunity = sub(opportunity, forgiven)
	}
	if healerProof {
		sample = opportunity
	}
	counts["dispel_opportunity_hundredths"] = round(mul(opportunity, integer(100)))
	if opportunity.Sign() == 0 || sample.Cmp(decimal(c.Scoring.Healer.UtilityMinOpportunities)) < 0 {
		return nil
	}
	// A DPS or tank joins the eligible healers for their own fair share
	// only. Other potential helpers do not dilute that share.
	if v.role != "healer" {
		return roleDispelPoints(done, opportunity, c.Scoring.Healer)
	}
	return fairShare(integer(done), opportunity)
}

// dispelCreditOff: the encounter withholds credit for this removing spell on
// this aura.
func dispelCreditOff(rule cfg.EncounterRule, e model.Event) bool {
	return slices.ContainsFunc(rule.DispelCreditOff, func(d cfg.DispelCreditOff) bool {
		return d.Aura == e.ExtraSpellID.V && slices.Contains(d.Removers, e.SpellID)
	})
}

// spans counts opportunities per cooldown: a trigger while the spell is
// ready opens one; it stays open (no new one) for a cooldown's length, as he
// could have used the spell at its start and had it back by then. A use
// answers the open opportunity and puts the spell on cooldown.
type spans struct {
	cooldown, ready, openAt int64
	opportunities, answered int64
}

func newSpans(start, cooldown int64) *spans {
	return &spans{cooldown: cooldown, ready: start, openAt: -1}
}

func (s *spans) trigger(t int64) {
	if t < s.ready {
		return
	}
	if s.openAt < 0 || t-s.openAt >= s.cooldown {
		s.opportunities++
		s.openAt = t
	}
}

func (s *spans) use(t int64) bool {
	answered := s.openAt >= 0
	if answered {
		s.answered++
	}
	s.openAt, s.ready = -1, t+s.cooldown
	return answered
}

func manaCooldowns(f model.Fight, events []model.Event, end int64, me, class string, v *playerView, all map[string]*playerView, c cfg.Config, counts map[string]int64) *big.Rat {
	var opportunities, answered, casts, returned, spring int64
	for _, cd := range c.Healers.ManaCooldowns {
		if cd.Class != class {
			continue
		}
		s := newSpans(f.StartMs, cd.CooldownMs)
		for _, e := range events {
			if e.TimeMs < f.StartMs || e.TimeMs > end {
				continue
			}
			mine := owner(f, e.Src.ID) == me
			switch {
			case e.Kind == model.CastSuccess && e.SpellID == cd.CastSpellID && mine && (!cd.OthersOnly || e.Dst.ID != "" && e.Dst.ID != me):
				casts++
				s.use(e.TimeMs)
			case e.Kind == model.Energize && mine && slices.Contains(cd.EnergizeSpellIDs, e.SpellID) && e.Dst.ID != me && all[e.Dst.ID] != nil:
				returned += max(int64(0), e.Amount.V)
			case e.InfoUnit != me && all[e.InfoUnit] != nil && all[e.InfoUnit].role == "healer" && e.PowerType == model.Some(0) && e.Power.Present && e.PowerMax.Present && e.PowerMax.V > 0 && 2*e.Power.V <= e.PowerMax.V && aliveAt(v, e.TimeMs):
				s.trigger(e.TimeMs)
			}
		}
		opportunities, answered = opportunities+s.opportunities, answered+s.answered
	}
	for _, e := range events {
		if e.Kind == model.Energize && e.TimeMs >= f.StartMs && e.TimeMs <= end && owner(f, e.Src.ID) == me && slices.Contains(c.Healers.ManaEvidenceSpellIDs, e.SpellID) && e.Dst.ID != me && all[e.Dst.ID] != nil {
			spring += max(int64(0), e.Amount.V)
		}
	}
	counts["mana_opportunities"], counts["mana_uses"], counts["mana_casts"] = opportunities, answered, casts
	counts["mana_returned_others"], counts["mana_spring_others"] = returned, spring
	if opportunities == 0 {
		return nil
	}
	return fairShare(integer(answered), integer(opportunities))
}

func battleRez(f model.Fight, events []model.Event, end int64, me, class string, v *playerView, all map[string]*playerView, c cfg.Config, counts map[string]int64) *big.Rat {
	wipe := cfg.WipeCall(f, c.Scoring.Death)
	revive := cfg.Revivals(events)
	accepted := func(i int, id string) bool {
		for j := i; j < len(events); j++ {
			if slices.Contains(revive[j], id) {
				return true
			}
			if j > i && events[j].Dst.ID == id && (events[j].IsDeath() || events[j].Kind == model.Resurrect) {
				return false
			}
		}
		return false
	}
	var opportunities, answered int64
	for _, rez := range c.Healers.BattleRez {
		if rez.Class != class {
			continue
		}
		s := newSpans(f.StartMs, rez.CooldownMs)
		for i, e := range events {
			if e.TimeMs < f.StartMs || e.TimeMs > end {
				continue
			}
			switch {
			case e.IsDeath() && all[e.Dst.ID] != nil && e.Dst.ID != me && (!wipe.Present || e.TimeMs <= wipe.V) && aliveAt(v, e.TimeMs):
				s.trigger(e.TimeMs)
			case e.Kind == model.Resurrect && e.SpellID == rez.SpellID && owner(f, e.Src.ID) == me:
				if accepted(i, e.Dst.ID) {
					s.use(e.TimeMs)
				} else {
					s.ready = e.TimeMs + s.cooldown // on cooldown, not an answer
				}
			}
		}
		opportunities, answered = opportunities+s.opportunities, answered+s.answered
	}
	counts["battle_rez_opportunities"], counts["battle_rez_accepted"] = opportunities, answered
	if opportunities == 0 {
		return nil
	}
	return fairShare(integer(answered), integer(opportunities))
}

// withHealerUtility builds a healer's Utility part and keeps it only when the
// fight has a score without it and it does not lower that score (can only
// add). A kept Utility never changes coverage (R1, see combine). parts[i] is the built-in
// utility part (not built for healers before 1.10.5); a dropped Utility
// keeps it, with its evidence and utility_not_counted.lowered.
func withHealerUtility(f model.Fight, v *playerView, all map[string]*playerView, parts []partResult, i int, weights map[string]float64, c cfg.Config) []partResult {
	parts = healerUtilityPart(f, v, all, parts, i, weights, c)
	if text := utilityOffText(c.Scoring.Healer.UtilityOff); text != "" {
		if parts[i].Evidence.Counts["utility_not_counted.lowered"] == 1 {
			text = parts[i].Evidence.Text + " " + text
		}
		parts[i].Evidence.Text = text
	}
	return parts
}

func healerUtilityPart(f model.Fight, v *playerView, all map[string]*playerView, parts []partResult, i int, weights map[string]float64, c cfg.Config) []partResult {
	measures, counts := healerUtility(f, v, all, c)
	base := parts[i]
	for k, n := range counts {
		base.Evidence.Counts[k] = n
	}
	parts[i] = base
	if len(measures) == 0 {
		return parts
	}
	measureWeights := enabledWeights(c.Scoring.Healer.UtilityWeights, func(m string) bool { return slices.Contains(c.Scoring.Healer.UtilityOff, m) })
	built := makePartExact("utility", measures, measureWeights, maps.Clone(base.Evidence.Counts), c)
	if counts["dispel_forgiven_hundredths"] > 0 {
		// A helper may be the only evidence of an aura's type, or push
		// exposure over the minimum. Don't let that new information eat
		// credit already earned from other dispels, mana or a battle rez.
		evidence := maps.Clone(base.Evidence.Counts)
		delete(evidence, "dispel_forgiven_hundredths")
		alt := slices.DeleteFunc(slices.Clone(measures), func(m measure) bool { return m.name == "dispels" })
		if r := dispelMeasure(f, roleDispelEvents(f, c), f.StartMs+duration(f).V, v, all, c, evidence, true); r != nil {
			alt = append(alt, measure{"dispels", r})
		}
		prior := makePartExact("utility", alt, measureWeights, evidence, c)
		if prior.Tenths.Present {
			with := keepUtility(slices.Clone(parts), i, prior, weights, c)
			now := keepUtility(parts, i, built, weights, c)
			x, _, _ := combine(with, weights, c)
			y, _, _ := combine(now, weights, c)
			if x.V > y.V {
				with[i].Evidence.Counts["dispel_healer_proof"] = 1
				return with
			}
			return now
		}
	}
	return keepUtility(parts, i, built, weights, c)
}

func keepUtility(parts []partResult, i int, built partResult, weights map[string]float64, c cfg.Config) []partResult {
	base := parts[i]
	if !built.Tenths.Present {
		return parts
	}
	// R1: a kept Utility stays out of the coverage basis, and counts only
	// on a fight that has a score without it and that it does not lower.
	built.addOnly = true
	with := slices.Clone(parts)
	with[i] = built
	b, _, _ := combine(parts, weights, c)
	if !b.Present {
		return parts
	}
	a, _, _ := combine(with, weights, c)
	if a.V >= b.V {
		return with
	}
	dropped := base
	dropped.Evidence.Counts = make(map[string]int64, len(built.Evidence.Counts)+1)
	for k, n := range built.Evidence.Counts {
		dropped.Evidence.Counts[k] = n
	}
	dropped.Evidence.Counts["utility_not_counted.lowered"] = 1
	dropped.Evidence.Text = "Utility not counted: it would have lowered the fight score, and utility can only add."
	parts[i] = dropped
	return parts
}
