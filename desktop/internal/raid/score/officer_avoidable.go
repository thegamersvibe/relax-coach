package score

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Keep raw, admitted facts even when officers exclude their scoring charge.
// No keys are emitted for the neutral policy or for a player with no such hit.
// Hits after the wipe call are never charged (cfg.WipeCall), so they are not
// counted as excluded or weighted either.
//
// officerAdmitted collects, per spell, the union of the event indexes the
// player's officer-touched mechanics admit (cfg.AvoidableHits), in first-seen
// order: two mechanics on one spell admit a shared hit once, as the built-in
// scorer's admitted map does. officerAvoidableHits writes the counts from it.
type officerAdmitted struct {
	spells []int64
	order  map[int64][]int
	seen   map[int64]map[int]bool
}

func (o *officerAdmitted) add(f model.Fight, m cfg.Mechanic) {
	if !m.Avoidable || m.Spell.ID <= 0 {
		return
	}
	if o.order == nil {
		o.order, o.seen = map[int64][]int{}, map[int64]map[int]bool{}
	}
	seen := o.seen[m.Spell.ID]
	if seen == nil {
		seen = map[int]bool{}
		o.seen[m.Spell.ID] = seen
		o.spells = append(o.spells, m.Spell.ID)
	}
	for i := range cfg.AvoidableHits(f.Events, m, f.Combatants) {
		if !seen[i] {
			seen[i] = true
			o.order[m.Spell.ID] = append(o.order[m.Spell.ID], i)
		}
	}
}

// officerAvoidableHits writes the classification count once per spell, kept
// apart from the scoring counts (avoidable_spell_<id>_*, absent for an
// excluded ability): the raid summary's top abilities and death review read it
// (pipeline). It equals the built-in per-spell count for the same night.
func officerAvoidableHits(f model.Fight, v *playerView, o officerAdmitted, c cfg.Config, counts map[string]int64) {
	call := cfg.WipeCall(f, c.Scoring.Death)
	afterCall := func(e model.Event) bool { return call.Present && e.TimeMs > call.V }
	for _, spell := range o.spells {
		var hits, damage int64
		for _, i := range o.order[spell] {
			e := f.Events[i]
			if e.Dst.ID == v.actor.ID && !afterCall(e) {
				hits++
				damage += effective(e.Amount, e.Overkill)
			}
		}
		suffix := strconv.FormatInt(spell, 10)
		if hits > 0 {
			counts["officer_avoidable_hits."+suffix] = hits
		}
		if damage > 0 {
			counts["officer_avoidable_damage."+suffix] = damage
		}
	}
}

// officerCarrierCounts keeps the carrier splash hits charged to the player.
func officerCarrierCounts(f model.Fight, v *playerView, m cfg.Mechanic, c cfg.Config, counts map[string]int64) {
	suffix := strconv.FormatInt(m.Spell.ID, 10)
	call := cfg.WipeCall(f, c.Scoring.Death)
	afterCall := func(e model.Event) bool { return call.Present && e.TimeMs > call.V }
	if m.Charge == cfg.ChargeCarrier {
		players := map[string]bool{}
		for _, p := range f.Players {
			players[p.ID] = true
		}
		var hits int64
		for _, h := range cfg.CarrierHits(f.Events, m, players, f.Owners, f.Combatants) {
			if h.Charged && h.Carrier == v.actor.ID && !afterCall(f.Events[h.Index]) {
				hits++
			}
		}
		if hits > 0 {
			counts["officer_carrier_hits."+suffix] = hits
		}
	}
}

// OfficerAvoidableExplanations joins only observed admitted hits to the policy
// that scored them. It never claims an impact for an unhit player or an exempt
// hit. The full per-ability lines are available to the evidence view; canonical
// part evidence keeps a bounded summary and the complete per-spell counts.
func OfficerAvoidableExplanations(encounterID int64, counts map[string]int64, c cfg.Config) []string {
	rule, _ := c.Encounter(encounterID)
	var lines []string
	done := map[string]bool{} // one line per ability and count, however many mechanics share it
	for _, m := range rule.Mechanics {
		weight, note := c.AvoidableAdjustment(encounterID, m.Spell.ID)
		if note == "" {
			continue
		}
		suffix := strconv.FormatInt(m.Spell.ID, 10)
		key, unit := "officer_avoidable_damage."+suffix, "damage"
		if m.Charge == cfg.ChargeCarrier {
			key, unit = "officer_carrier_hits."+suffix, "splash hits"
		}
		amount := counts[key]
		if amount <= 0 || done[key] {
			continue
		}
		done[key] = true
		consequence := "weighted"
		if weight == 0 {
			consequence = "excluded"
		} else if counts["measured.avoidable"] != 1 {
			consequence = "not scored (avoidable unmeasured)"
		}
		lines = append(lines, fmt.Sprintf("%s: %s; %d %s %s.", m.Spell.Name, note, amount, unit, consequence))
	}
	return lines
}

func officerEvidenceSummary(lines []string) string {
	var out string
	for _, line := range lines {
		next := strings.TrimSpace(out + " " + line)
		if utf8.RuneCountInString(next) > 200 {
			break
		}
		out = next
	}
	if out == "" {
		return "Officer avoidable policy changed an observed charge; per-ability counts are recorded."
	}
	return out
}
