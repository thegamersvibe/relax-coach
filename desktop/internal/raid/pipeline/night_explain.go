package pipeline

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"unicode"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// NightExplanations projects the scored evidence, never re-scores it. Both
// producers call this while the live death rows and avoidable tallies exist.
func NightExplanations(run fights.Run, scores []model.NightScore, deaths []DeathView, avoid AvoidTally, dropped []model.DroppedPull, c cfg.Config) (map[string]result.Explanation, error) {
	if run.Kind != model.RunRaid {
		return nil, nil
	}
	skips := playerEvidenceSkips(run.Kind, run.Fights, dropped, c)
	counted := avoid.Without(skips)
	deaths = countedDeaths(deaths, skips)
	fightsByID := map[string]model.Fight{}
	for _, f := range run.Fights {
		fightsByID[f.ID] = f
	}
	byID := map[string]model.NightScore{}
	for _, s := range scores {
		byID[s.PlayerID] = s
	}
	out := map[string]result.Explanation{}
	for _, a := range (result.Input{Kind: run.Kind, Fights: run.Fights, Roster: run.Roster}).NightRoster() {
		s := byID[a.ID]
		summary, err := score.NightRoleParts(run.Kind, run.Fights, s, c)
		if err != nil {
			return nil, err
		}
		var mine []DeathView
		for _, d := range deaths {
			if d.Player == a.Name && d.Fight != "trash" {
				mine = append(mine, d)
			}
		}
		why, next := raiderCard(run.Roster, ExplainInput{Night: s, Summary: summary, Fights: fightsByID, Deaths: mine, Avoidable: counted.Player[a.ID], AvoidRoles: counted.Roles, DamageTaken: counted.Taken[a.ID], Config: c, RunKind: run.Kind, MeleeCells: meleeCellsReady, Swings: counted.Swings})
		if len(why)+len(next) > 0 {
			out[a.ID] = result.Explanation{Why: why, Next: next}
		}
	}
	return out, nil
}

// raiderCard is the last step of both display and publication. Rank by the
// same weighted gap as ExplainPlayer. These are comparison points, NOT a
// re-score of the night or a prediction of the gain from one action.
func raiderCard(roster []model.Actor, in ExplainInput) ([]string, []string) {
	why, next := ExplainPlayer(in)
	if in.Summary.Role == "" {
		if in.Night.UnrankedReason == model.ReasonNoKills {
			why = []string{killsOnlyLine(in)}
		}
		return personalLines(roster, in.Night.PlayerID, why), nil
	}
	type reason struct {
		gap  *big.Rat
		line string
	}
	var losses []reason
	var missing []string
	rows, _ := NightParts(in.Summary, in.Config)
	weights := roleWeights(in.Summary.Role, in.Config)
	total := new(big.Rat)
	for name, w := range weights {
		if in.Summary.Parts[name] != nil {
			total.Add(total, new(big.Rat).SetFloat64(w))
		}
	}
	counted, _ := countedFights(in)
	for _, row := range rows {
		name := strings.ToLower(row.Name)
		p := in.Summary.Parts[name]
		if p == nil {
			// A pull-specific reason takes precedence over a generic absence.
			line := row.Name + ": not measured. No usable data on the counted pulls."
			if row.Score == "not built" {
				line = row.Name + " was excluded: no measures were built for this role. It cost you 0 points."
			}
			if name == "utility" && in.Summary.Role == "healer" {
				switch utilityStatus(in, counted) {
				case "notCounted":
					line = "Utility didn't count: it would have lowered your score. It can only help."
				case "excluded":
					continue // switchLines names the officer rule
				default:
					line = "Utility: no bonus measured on the counted pulls. It can only help."
				}
			}
			if name == "mana" {
				continue
			} // manaLine reports the available facts
			missing = append(missing, line)
			continue
		}
		if total.Sign() == 0 {
			continue
		}
		gap := new(big.Rat).Sub(big.NewRat(100, 1), p)
		gap.Mul(gap, new(big.Rat).SetFloat64(weights[name])).Quo(gap, total)
		if gap.Sign() <= 0 || gap.FloatString(1) == "0.0" {
			continue
		}
		if name == "mana" {
			// Recovery is a conditional suggestion: cooldown ready is not proof
			// that an item was in the player's bags.
			if advice := recoveryAction(in, counted, gap); advice != "" {
				next = append(next, advice)
			}
			continue
		}
		if name == "utility" && in.Summary.Role == "healer" {
			continue
		} // never call a bonus a loss
		line := fmt.Sprintf("%s %s/100 (−%s weighted points)", row.Name, row.Score, gap.FloatString(1))
		// Preserve the live healer's specific explanation, rather than adding
		// the same loss twice. Other roles get a concrete pull, not pooled ratios.
		for i, s := range why {
			if strings.HasPrefix(s, row.Name+" "+row.Score+" (−") {
				line = s
				why[i] = ""
				break
			}
		}
		if strings.HasSuffix(line, "weighted points)") {
			line += pullExample(in, counted, name)
		}
		losses = append(losses, reason{gap, line})
	}
	slices.SortStableFunc(losses, func(a, b reason) int { return b.gap.Cmp(a.gap) })
	var ordered []string
	for _, r := range losses {
		ordered = append(ordered, r.line)
	}
	// In a one-pull card, distinguish the pull's figures from night context.
	if len(in.Night.Fights) == 1 {
		for i := range ordered {
			ordered[i] = "Pull 1: " + ordered[i]
		}
		for i := range missing {
			missing[i] = "Pull 1: " + missing[i]
		}
	}
	for _, l := range why {
		if l != "" && !strings.HasPrefix(l, "Wipes: ") && !slices.Contains(ordered, l) {
			ordered = append(ordered, l)
		}
	}
	ordered = append(ordered, missing...)
	for _, l := range why {
		if strings.HasPrefix(l, "Wipes: ") {
			ordered = append(ordered, l)
		}
	}
	for i, l := range next {
		switch {
		case strings.HasPrefix(l, "Prepare: "):
			next[i] = "Before the first pull, " + strings.ReplaceAll(strings.TrimPrefix(l, "Prepare: "), "_", " ")
		case strings.HasPrefix(l, "Keep carrier splash"), strings.HasPrefix(l, "Stay off the boss"):
			next[i] = l + mechanicMoment(in, counted, strings.HasPrefix(l, "Keep carrier"))
		}
	}
	return personalLines(roster, in.Night.PlayerID, ordered), personalLines(roster, in.Night.PlayerID, next)
}

func roleWeights(role string, c cfg.Config) map[string]float64 {
	w := c.Scoring.Weights.DPS
	switch role {
	case "healer":
		w = c.Scoring.Weights.Healer
	case "tank":
		w = c.Scoring.Weights.Tank
	}
	return map[string]float64{"output": w.Output, "activity": w.Activity, "mechanics": w.Mechanics, "utility": w.Utility, "preparation": w.Preparation, "mana": w.Mana}
}

// Utility flags are meaningful only on contributing healer fights. Absence
// alone never proves that officers disabled anything.
func utilityStatus(in ExplainInput, counted map[string]*big.Rat) string {
	for _, fs := range in.Night.Fights {
		if fs.Role != "healer" || counted[fs.FightID] == nil {
			continue
		}
		for _, p := range fs.Parts {
			if p.Name == "utility" {
				c := p.Evidence.Counts
				if c["utility_not_counted.lowered"] == 1 {
					return "notCounted"
				}
				if c["utility_off.dispels"] == 1 && c["utility_off.mana"] == 1 && c["utility_off.battle_rez"] == 1 {
					return "excluded"
				}
			}
		}
	}
	return ""
}

// pullExample names one low measured boss pull, not necessarily the fight
// that moved the night most. Never use a skipped pull for an example.
func pullExample(in ExplainInput, counted map[string]*big.Rat, name string) string {
	var example string
	low := int64(1000)
	for _, fs := range in.Night.Fights {
		f := in.Fights[fs.FightID]
		if !f.Boss || f.Name == "" || counted[f.ID] == nil || counted[f.ID].Sign() == 0 {
			continue
		}
		for _, p := range fs.Parts {
			if p.Name == name && p.Tenths.Present && p.Tenths.V < low {
				low = p.Tenths.V
				example = ". On " + f.Name + ": " + Tenths(p.Tenths, "") + "/100."
			}
		}
	}
	return example
}

func mechanicMoment(in ExplainInput, counted map[string]*big.Rat, splash bool) string {
	for _, fs := range in.Night.Fights {
		f := in.Fights[fs.FightID]
		if !f.Boss || f.Name == "" || counted[f.ID] == nil || counted[f.ID].Sign() == 0 {
			continue
		}
		for _, p := range fs.Parts {
			if p.Name != "mechanics" || !p.Tenths.Present {
				continue
			}
			c := p.Evidence.Counts
			if splash && carrierHits(c) > 0 && c["measured.avoidable"] == 1 && c["points_tenths.avoidable"] < 1000 || !splash && c["aggro_episodes"] > 0 && c["measured.boss_swings"] == 1 && c["points_tenths.boss_swings"] < 1000 {
				return ". For example: " + f.Name + "."
			}
		}
	}
	return ""
}

func recoveryAction(in ExplainInput, counted map[string]*big.Rat, gap *big.Rat) string {
	for _, fs := range in.Night.Fights {
		f := in.Fights[fs.FightID]
		if fs.Role != "healer" || !f.Boss || f.Name == "" || counted[f.ID] == nil || counted[f.ID].Sign() == 0 {
			continue
		}
		for _, p := range fs.Parts {
			c := p.Evidence.Counts
			if p.Name == "mana" && p.Tenths.Present && c["measured.dry_recovery"] == 1 && c["points_tenths.dry_recovery"] < 1000 && c["dry_opportunities"] > c["dry_credited"] && c["dry_ready_ms"] >= 1000 {
				return fmt.Sprintf("On %s, use a mana recovery if available when you run dry. You spent %d s dry with one off cooldown (part of a %s-point gap).", f.Name, c["dry_ready_ms"]/1000, gap.FloatString(1))
			}
		}
	}
	return ""
}

// Labels may come from the log. A first name alone, a possessive, or a
// hidden display control must not bypass the roster check. Filter before
// the cap so a discarded line never takes a slot from another fact.
func personalLines(roster []model.Actor, own string, lines []string) []string {
	words := func(s string) []string {
		s = strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Cf, r) || unicode.IsMark(r) || strings.ContainsRune("\u115f\u1160\u3164\uffa0", r) {
				return -1
			}
			return unicode.ToLower(r)
		}, s)
		return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	}
	others := map[string]bool{}
	for _, a := range roster {
		if a.ID != own {
			if forms := words(a.Name); len(forms) > 0 {
				others[forms[0]] = true
			}
		}
	}
	var out []string
	for _, line := range lines {
		if line != "" && !slices.ContainsFunc(words(line), func(w string) bool { return others[w] }) {
			out = append(out, line)
		}
	}
	return out
}

func nightBreakdown([]model.Fight, model.NightScore, score.NightSummary, cfg.Config) (result.Breakdown, error) {
	return result.Breakdown{}, nil
}
