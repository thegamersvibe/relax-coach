package pipeline

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// NightExplanations projects the scored evidence, never re-scores it. Both
// producers call this while the live death rows and avoidable tallies exist.
// cost is the scorer's own answer (score.Night.Cost) after its Result.
func NightExplanations(run fights.Run, scores []model.NightScore, deaths []DeathView, avoid AvoidTally, dropped []model.DroppedPull, c cfg.Config, includeBreakdown bool, cost func(string, score.Mistake) model.Opt) (map[string]result.Explanation, map[string]result.Breakdown, error) {
	if run.Kind != model.RunRaid {
		return nil, nil, nil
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
	var splits map[string]result.Breakdown
	if includeBreakdown {
		splits = map[string]result.Breakdown{}
	}
	for _, a := range (result.Input{Kind: run.Kind, Fights: run.Fights, Roster: run.Roster}).NightRoster() {
		s := byID[a.ID]
		summary, err := score.NightRoleParts(run.Kind, run.Fights, s, c)
		if err != nil {
			return nil, nil, err
		}
		if includeBreakdown {
			splits[a.ID], err = nightBreakdown(run.Fights, s, summary, c)
			if err != nil {
				return nil, nil, err
			}
		}
		var mine []DeathView
		for _, d := range deaths {
			if d.Player == a.Name && d.Fight != "trash" {
				mine = append(mine, d)
			}
		}
		why, next := raiderCard(run.Roster, ExplainInput{Night: s, Summary: summary, Fights: fightsByID, Deaths: mine, Avoidable: counted.Player[a.ID], AvoidRoles: counted.Roles, Config: c, RunKind: run.Kind, MeleeCells: meleeCellsReady, Swings: counted.Swings, dropped: dropped, Cost: func(m score.Mistake) model.Opt { return cost(a.ID, m) }})
		if len(why)+len(next) > 0 {
			out[a.ID] = result.Explanation{Why: why, Next: next}
		}
	}
	return out, splits, nil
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
		adds string // the example pull's listed adds, a line of its own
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
	// One basis for Why, the sort and Next (COMPILED D20, D27): for every role
	// ExplainPlayer splits the published shortfall with healerLosses, so the
	// card uses the same split; a missing entry is zero. The nominal estimate
	// below is only the fallback for a night without published tenths.
	healer := healerLosses(in)
	for _, row := range rows {
		name := strings.ToLower(row.Name)
		p := in.Summary.Parts[name]
		if p == nil {
			// A pull-specific reason takes precedence over a generic absence.
			// The sentence follows the stored state (COMPILED D14b), not the
			// table word: notMeasured, or notBuilt for an excluded part.
			line := row.Name + ": not measured. No usable data on the counted pulls."
			if slices.Contains(in.Summary.ExcludedParts, name) {
				line = row.Name + ": not scored for you tonight. It cost you 0 points."
			}
			if name == "utility" {
				switch utilityStatus(in, counted) {
				case "notCounted":
					// Only the pulls where Utility could be scored were
					// compared; others had too few chances (COMPILED D30a).
					line = "On the pulls where Utility could be scored, it would have lowered your score, so it didn't count. It can only help."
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
		if healer != nil {
			gap = new(big.Rat)
			if v := healer[name]; v != nil {
				gap.Set(v)
			}
		}
		if gap.Sign() <= 0 || gap.FloatString(1) == "0.0" {
			continue
		}
		if name == "mana" {
			for i, s := range why {
				if strings.HasPrefix(s, "Mana: ") {
					losses = append(losses, reason{gap: gap, line: fmt.Sprintf("Managing mana (−%s weighted points): %s", gap.FloatString(1), strings.TrimPrefix(s, "Mana: "))})
					why[i] = ""
					break
				}
			}
			// Recovery is a conditional suggestion: cooldown ready is not proof
			// that an item was in the player's bags.
			// Insert by its cost so Next stays largest first (COMPILED D22b).
			if cost := in.cost(score.Mistake{Dry: true}); cost > 0 {
				points := big.NewRat(cost, tenthsPerPoint)
				if advice := recoveryAction(in, counted, points); advice != "" {
					next = insertByGap(next, advice, points)
				}
			}
			continue
		}
		if name == "utility" {
			continue
		} // never call a bonus a loss, for any role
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
		adds := ""
		if strings.HasSuffix(line, "weighted points)") {
			var example string
			example, adds = pullExample(in, counted, name, result.ExplainMaxLineUnits-result.LineUnits(line)-len("Pull 999: "))
			line += example
		}
		losses = append(losses, reason{gap, line, adds})
	}
	slices.SortStableFunc(losses, func(a, b reason) int { return b.gap.Cmp(a.gap) })
	var ordered []string
	for _, r := range losses {
		ordered = append(ordered, r.line)
	}
	// In a one-pull card, distinguish the pull's figures from night context.
	// The prefix uses the night's pull number, as the example does
	// (COMPILED D32), so "Pull 1: … Example: pull 2" never appears.
	if len(in.Night.Fights) == 1 {
		prefix := "Pull 1: "
		if f, ok := in.Fights[in.Night.Fights[0].FightID]; ok && f.Boss {
			prefix = fmt.Sprintf("Pull %d: ", pullNumber(in, f))
		}
		for i := range ordered {
			ordered[i] = prefix + ordered[i]
		}
		for i := range missing {
			missing[i] = prefix + missing[i]
		}
	}
	// The adds line names its pull itself, so it goes in after the prefixes.
	for i := len(losses) - 1; i >= 0; i-- {
		if losses[i].adds != "" {
			ordered = slices.Insert(ordered, i+1, losses[i].adds)
		}
	}
	for _, l := range why {
		// A night card has no mana line when the night role's mana weight
		// is 0; a no-peer line speaks about the night (COMPILED D22).
		if l == "" || strings.HasPrefix(l, "Wipes: ") || strings.HasPrefix(l, "Mana: ") && weights["mana"] == 0 {
			continue
		}
		if strings.Contains(l, " not scored: no other ") {
			l = strings.Replace(l, " on this pull", " on some pulls", 1)
		}
		if !slices.Contains(ordered, l) {
			ordered = append(ordered, l)
		}
	}
	ordered = append(ordered, missing...)
	for _, l := range why {
		if strings.HasPrefix(l, "Wipes: ") {
			if i := strings.Index(l, " ("); i >= 0 {
				l = l[:i] // the weights and the coverage note are not player words
			}
			ordered = append(ordered, l)
		}
	}
	for i, l := range ordered {
		ordered[i] = strings.Replace(l, "; stock unknown", "", 1)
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

// Utility flags are read on every contributing fight, for every role: Utility
// can only add points (COMPILED D14). Absence alone never proves that officers
// disabled anything.
func utilityStatus(in ExplainInput, counted map[string]*big.Rat) string {
	for _, fs := range in.Night.Fights {
		if counted[fs.FightID] == nil {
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
// that moved the night most. Never use a skipped pull for an example. The
// bracketed points before it are the night-wide gap, so the example says
// which attempt it was, whom that pull was compared with and, if the player
// died in it, when (COMPILED D32).
//
// It fits in room units of the line: the boss name gives way first, then the
// note on the death, never whom the player was compared with. The second
// string is the pull's addsLine.
func pullExample(in ExplainInput, counted map[string]*big.Rat, name string, room int) (string, string) {
	var best model.Fight
	var score model.Opt
	var part model.Part
	role := ""
	against := ""
	low := int64(fullTenths)
	for _, fs := range in.Night.Fights {
		f := in.Fights[fs.FightID]
		if !f.Boss || f.Name == "" || counted[f.ID] == nil || counted[f.ID].Sign() == 0 {
			continue
		}
		for _, p := range fs.Parts {
			if p.Name == name && p.Tenths.Present && p.Tenths.V < low {
				low, best, score, against, part, role = p.Tenths.V, f, p.Tenths, comparedWith(p, f), p, fs.Role
			}
		}
	}
	if !score.Present {
		return "", ""
	}
	number := pullNumber(in, best)
	outcome := ""
	if best.Success.Present {
		outcome = map[bool]string{true: " (kill)", false: " (wipe)"}[best.Success.V == 1]
	}
	before, after := fmt.Sprintf(" across the night. Example: pull %d, ", number), fmt.Sprintf("%s, %s/100.", outcome, Tenths(score, ""))+against
	example := before + result.CutUnits(best.Name, max(1, room-result.LineUnits(before+after))) + after
	length := best.EndMs - best.StartMs
	if best.DurationMs.Present {
		length = best.DurationMs.V
	}
	for _, d := range in.Deaths {
		if d.fightID == best.ID && d.timeMs >= best.StartMs && length > 0 {
			note := " You died at " + fightClock(d.timeMs-best.StartMs) + " of " + fightClock(length) + "."
			if result.LineUnits(example+note) <= room {
				example += note
			}
			break
		}
	}
	return example, addsLine(number, part, role)
}

// pullNumber counts the night's boss pulls in time order; a dropped pull is
// not one of them, so it never shifts the number (COMPILED D32).
func pullNumber(in ExplainInput, best model.Fight) int {
	number := 1
	for _, f := range in.Fights {
		if f.Boss && (f.StartMs < best.StartMs || f.StartMs == best.StartMs && f.ID < best.ID) && !slices.ContainsFunc(in.dropped, func(d model.DroppedPull) bool { return d.FightID == f.ID }) {
			number++
		}
	}
	return number
}

// fightClock is a time into a fight as m:ss.
func fightClock(ms int64) string {
	s := ms / msPerSecond
	return fmt.Sprintf("%d:%02d", s/60, s%60)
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
			if splash && carrierHits(c) > 0 && c["measured.avoidable"] == 1 && c["points_tenths.avoidable"] < fullTenths || !splash && c["aggro_episodes"] > 0 && c["measured.boss_swings"] == 1 && c["points_tenths.boss_swings"] < fullTenths {
				return ". For example: " + f.Name + "."
			}
		}
	}
	return ""
}

// msPerSecond converts the evidence's millisecond counts to whole seconds.
const msPerSecond = int64(time.Second / time.Millisecond)

// recoveryAction is the healer's mana advice. Its points are the night's gain
// with every missed recovery used; the pull is an example.
func recoveryAction(in ExplainInput, counted map[string]*big.Rat, points *big.Rat) string {
	// Name the qualifying pull with the largest dry time (COMPILED D22); the
	// first of equals wins.
	best, bestMs := "", int64(0)
	for _, fs := range in.Night.Fights {
		f := in.Fights[fs.FightID]
		if fs.Role != "healer" || !f.Boss || f.Name == "" || counted[f.ID] == nil || counted[f.ID].Sign() == 0 {
			continue
		}
		for _, p := range fs.Parts {
			c := p.Evidence.Counts
			if p.Name == "mana" && p.Tenths.Present && c["measured.dry_recovery"] == 1 && c["points_tenths.dry_recovery"] < fullTenths && c["dry_opportunities"] > c["dry_credited"] && c["dry_ready_ms"] >= msPerSecond && c["dry_ready_ms"] > bestMs {
				bestMs = c["dry_ready_ms"]
				best = fmt.Sprintf("Use a mana recovery if available when you run dry (−%s points). For example: on %s you spent %d s dry with one off cooldown.", points.FloatString(1), f.Name, c["dry_ready_ms"]/msPerSecond)
			}
		}
	}
	return best
}

var nextGap = regexp.MustCompile(`−([0-9]+(?:\.[0-9]+)?) points\)$`)

// insertByGap puts line before the first action whose stated loss is smaller
// than gap. An action without a stated loss keeps its place.
func insertByGap(next []string, line string, gap *big.Rat) []string {
	for i, l := range next {
		m := nextGap.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		if v, ok := new(big.Rat).SetString(m[1]); ok && v.Cmp(gap) < 0 {
			return slices.Insert(next, i, line)
		}
	}
	return append(next, line)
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

// nightBreakdown follows the app's night table, never the union of fight
// exclusions. Use the same exact aggregation a second time for coverage:
// change only the observed value on private copies, not presence, role,
// fight totals or any input to the choice of contributing pulls.
func nightBreakdown(fights []model.Fight, n model.NightScore, summary score.NightSummary, c cfg.Config) (result.Breakdown, error) {
	b := result.Breakdown{Role: summary.Role}
	if summary.Role == "" {
		return b, nil
	}
	shadow := n
	shadow.Fights = slices.Clone(n.Fights)
	for i := range shadow.Fights {
		fs := &shadow.Fights[i]
		fs.Parts = slices.Clone(fs.Parts)
		for j := range fs.Parts {
			p := &fs.Parts[j]
			if p.Tenths.Present {
				p.Tenths = model.Some(int64(p.Coverage) * 10)
			}
		}
	}
	coverage, err := score.NightRoleParts(model.RunRaid, fights, shadow, c)
	if err != nil {
		return b, err
	}
	rows, _ := NightParts(summary, c)
	weights := roleWeights(summary.Role, c)
	for _, row := range rows {
		k := strings.ToLower(row.Name)
		w, _ := new(big.Rat).SetString(strconv.FormatFloat(weights[k], 'f', -1, 64))
		if w == nil {
			return b, fmt.Errorf("invalid part weight")
		}
		hundredths := new(big.Rat).Mul(w, big.NewRat(100, 1))
		if !hundredths.IsInt() || !hundredths.Num().IsInt64() {
			return b, fmt.Errorf("part weight exceeds reader precision")
		}
		r := result.BreakdownPart{Part: k, State: "notMeasured", Weight: hundredths.Num().Int64()}
		if points := summary.Parts[k]; points != nil {
			if coverage.Parts[k] == nil {
				return b, fmt.Errorf("missing part coverage")
			}
			r.State = "measured"
			r.Tenths = model.Some(roundedInteger(new(big.Rat).Mul(points, big.NewRat(10, 1))))
			r.Coverage = int(roundedInteger(coverage.Parts[k]))
		} else {
			if slices.Contains(summary.ExcludedParts, k) {
				r.State = "notBuilt"
			}
			if k == "utility" {
				counted, _ := score.NightContributing(model.RunRaid, fights, n, summary.Role, c)
				if state := utilityStatus(ExplainInput{Night: n}, counted); state != "" {
					r.State = state
				}
			}
		}
		b.Parts = append(b.Parts, r)
	}
	return b, nil
}

func roundedInteger(v *big.Rat) int64 {
	// Same rounding as Decimal, one display unit at a time.
	n, _ := strconv.ParseInt(v.FloatString(0), 10, 64)
	return n
}
