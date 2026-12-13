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
func officerAvoidableCounts(f model.Fight, v *playerView, m cfg.Mechanic, c cfg.Config, counts map[string]int64) {
	suffix := strconv.FormatInt(m.Spell.ID, 10)
	call := cfg.WipeCall(f, c.Scoring.Death)
	afterCall := func(e model.Event) bool { return call.Present && e.TimeMs > call.V }
	if m.Avoidable {
		var hits, damage int64
		for i := range cfg.AvoidableHits(f.Events, m, f.Combatants) {
			e := f.Events[i]
			if e.Dst.ID == v.actor.ID && !afterCall(e) {
				hits++
				damage += effective(e.Amount, e.Overkill)
			}
		}
		// The classification count, kept apart from the scoring counts
		// (avoidable_spell_<id>_*, absent for an excluded ability): the raid
		// summary's top abilities and death review read it (pipeline).
		if hits > 0 {
			counts["officer_avoidable_hits."+suffix] = hits
		}
		if damage > 0 {
			counts["officer_avoidable_damage."+suffix] = damage
		}
	}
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
	for _, m := range rule.Mechanics {
		weight, note := c.AvoidableAdjustment(encounterID, m.Spell.ID)
		if note == "" {
			continue
		}
		suffix := strconv.FormatInt(m.Spell.ID, 10)
		amount, unit := counts["officer_avoidable_damage."+suffix], "damage"
		if m.Charge == cfg.ChargeCarrier {
			amount, unit = counts["officer_carrier_hits."+suffix], "splash hits"
		}
		if amount <= 0 {
			continue
		}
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
