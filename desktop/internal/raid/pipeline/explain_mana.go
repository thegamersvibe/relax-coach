package pipeline

import (
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func explainWeights(c cfg.Config, role string) map[string]float64 {
	w := c.Scoring.Weights.DPS
	if role == "healer" {
		w = c.Scoring.Weights.Healer
	} else if role == "tank" {
		w = c.Scoring.Weights.Tank
	}
	return map[string]float64{"output": w.Output, "activity": w.Activity, "mechanics": w.Mechanics, "utility": w.Utility, "preparation": w.Preparation, "mana": w.Mana}
}

// Use authored decimals, as in score.decimal, including for equal remainders.
func lossWeight(w float64) *big.Rat {
	r, _ := new(big.Rat).SetString(strconv.FormatFloat(w, 'f', -1, 64))
	return r
}

// measuredShare returns the share of the nominal part weight that combined.
// A missing prep measure or lone healer can shrink the part itself before
// coverage is reported. In those cases read the original measured weights.
func measuredShare(p model.Part, role string, c cfg.Config) *big.Rat {
	counts := p.Evidence.Counts
	if p.Name == "preparation" || p.Name == "mana" || p.Name == "mechanics" && role == "healer" {
		total, measured := new(big.Rat), new(big.Rat)
		for m, w := range c.Scoring.MeasureWeights[p.Name] {
			if p.Name == "mana" && counts["mana_off."+m] == 1 {
				continue
			}
			weight := lossWeight(w)
			total.Add(total, weight)
			if counts["measured."+m] == 1 {
				measured.Add(measured, weight)
			}
		}
		if measured.Sign() > 0 {
			return measured.Quo(measured, total)
		}
	}
	if p.Name == "output" && counts["measured.healer_team"] == 1 && counts["measured.healer_individual"] == 0 {
		return lossWeight(c.Scoring.Healer.TeamShare)
	}
	return big.NewRat(int64(p.Coverage), fullPoints)
}

// groupShares are the night's shares of the boss pulls and the trash, as the
// score reads them; a group with no weight leaves the whole night to the other.
func groupShares(hasBoss, hasTrash bool, c cfg.Config) (boss, trash *big.Rat) {
	n := c.Scoring.Night
	one := big.NewRat(1, 1)
	trash = lossWeight(min(n.TrashShare, n.MaxTrashShare))
	if cap := new(big.Rat).Sub(one, lossWeight(n.MinBossShare)); cap.Cmp(trash) < 0 {
		trash = cap
	}
	if !hasBoss {
		trash = one
	} else if !hasTrash {
		trash = new(big.Rat)
	}
	return new(big.Rat).Sub(one, trash), trash
}

// healerLosses attributes the published shortfall, not a second estimate
// of the score, for every role (COMPILED D27; the name is historical). In
// each pull the relative losses are measured weight times missing points.
// Split only the remaining gap after Utility in that ratio: a kept Utility
// at parity costs nothing, and a lift reduces the gap only on that pull. A
// part with no driver still owns its share of the gap. It returns nil only
// when the night publishes no tenths; callers then use the nominal estimate.
func healerLosses(in ExplainInput) map[string]*big.Rat {
	if !in.Night.Tenths.Present {
		return nil
	}
	counted, _ := countedFights(in)
	type group struct {
		weight big.Rat
		loss   map[string]*big.Rat
	}
	boss, trash := group{loss: map[string]*big.Rat{}}, group{loss: map[string]*big.Rat{}}
	for _, fs := range in.Night.Fights {
		w := counted[fs.FightID]
		if w == nil || w.Sign() == 0 || fs.Coverage == 0 {
			continue
		}
		g := &boss
		if !in.Fights[fs.FightID].Boss {
			g = &trash
		}
		// NightContributing includes short-pull and farm factors; the night
		// additionally weights scored pulls within each group by coverage.
		covered := new(big.Rat).Mul(w, big.NewRat(int64(fs.Coverage), 1))
		g.weight.Add(&g.weight, covered)
		weights := explainWeights(in.Config, fs.Role)
		losses, total := map[string]*big.Rat{}, new(big.Rat)
		for _, p := range fs.Parts {
			if !p.Tenths.Present || p.NotBuilt || p.Name == "utility" {
				continue
			}
			l := new(big.Rat).Mul(lossWeight(weights[p.Name]), measuredShare(p, fs.Role, in.Config))
			l.Mul(l, big.NewRat(fullTenths-p.Tenths.V, 1))
			total.Add(total, l)
			losses[p.Name] = l
		}
		if total.Sign() == 0 {
			continue
		}
		scale := new(big.Rat).Mul(covered, big.NewRat(fullTenths-fs.Tenths.V, 1))
		scale.Quo(scale, total)
		for name, l := range losses {
			if g.loss[name] == nil {
				g.loss[name] = new(big.Rat)
			}
			g.loss[name].Add(g.loss[name], l.Mul(l, scale))
		}
	}
	bossShare, trashShare := groupShares(boss.weight.Sign() > 0, trash.weight.Sign() > 0, in.Config)
	loss := map[string]*big.Rat{}
	for _, name := range explainParts {
		loss[name] = new(big.Rat)
	}
	for _, row := range []struct {
		g *group
		s *big.Rat
	}{{&boss, bossShare}, {&trash, trashShare}} {
		g := row.g
		if g.weight.Sign() == 0 {
			continue
		}
		k := new(big.Rat).Quo(row.s, &g.weight)
		for name, l := range g.loss {
			loss[name].Add(loss[name], l.Mul(l, k))
		}
	}
	return apportionLoss(loss, fullTenths-in.Night.Tenths.V)
}

// Reconcile tenths once, in part order for tied remainders. Independent
// rounding can otherwise make the parts contradict the published score.
func apportionLoss(loss map[string]*big.Rat, gap int64) map[string]*big.Rat {
	total := new(big.Rat)
	for _, l := range loss {
		total.Add(total, l)
	}
	if total.Sign() == 0 {
		return loss
	}
	left := gap
	fractions := map[string]*big.Rat{}
	order := slices.Clone(explainParts)
	for _, name := range order {
		l := loss[name]
		l.Mul(l, big.NewRat(gap, 1)).Quo(l, total)
		whole := new(big.Int).Quo(l.Num(), l.Denom()).Int64()
		left -= whole
		fractions[name] = new(big.Rat).Sub(l, big.NewRat(whole, 1))
		loss[name] = big.NewRat(whole, tenthsPerPoint)
	}
	slices.SortStableFunc(order, func(a, b string) int { return fractions[b].Cmp(fractions[a]) })
	for _, name := range order[:left] {
		loss[name].Add(loss[name], big.NewRat(1, tenthsPerPoint))
	}
	return loss
}

// healerDriverShown: the scoring 1.10.5 healer drivers (answered Output,
// need-aware Activity) are rendered Why lines, not only diagnostics (D9,
// second opinion #7): they state a measure the 1.10.4 card never showed.
func healerDriverShown(in ExplainInput, name string, e partEvidence) bool {
	if in.Summary.Role != "healer" {
		return false
	}
	c := e.sum
	switch name {
	case "output":
		return len(e.external) == 0 && in.Config.Scoring.Healer.OutputMethod == cfg.OutputAnswered && c["team_answered"] > 0
	case "activity":
		return c["need_ms"] > 0 && c["need_ms"]-c["forced_idle_ms"] > 0
	}
	return false
}

// switchLines names every officer switch that changed a healer score on the
// counted pulls (D9, second opinion #8c): the team charge and Utility switch
// texts the engine stored, and each debuff whose dispels were switched off,
// by name when the log has it and by aura id.
func switchLines(in ExplainInput) []string {
	counted, _ := countedFights(in)
	var lines []string
	auras := map[int64]bool{}
	for _, fs := range in.Night.Fights {
		if counted[fs.FightID] == nil || fs.Role != "healer" {
			continue
		}
		for _, p := range fs.Parts {
			if p.Name != "output" && p.Name != "utility" {
				continue
			}
			for _, s := range strings.SplitAfter(p.Evidence.Text, ". ") {
				if s = strings.TrimSpace(s); strings.HasSuffix(s, "turned off by officers.") && !slices.Contains(lines, s) {
					lines = append(lines, s)
				}
			}
			for k := range p.Evidence.Counts {
				if id, err := strconv.ParseInt(strings.TrimPrefix(k, "dispel_off_aura."), 10, 64); err == nil && strings.HasPrefix(k, "dispel_off_aura.") {
					auras[id] = true
				}
			}
		}
	}
	if len(auras) == 0 {
		return lines
	}
	ids := slices.Sorted(maps.Keys(auras))
	var names []string
	for _, id := range ids {
		names = append(names, debuffName(in, id))
	}
	text := names[0]
	if len(names) > 1 {
		text = strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
	return append(lines, "Dispels of "+text+" turned off by officers.")
}

// debuffName is "Name (id)" when a counted pull logged the aura's name,
// else "debuff id".
func debuffName(in ExplainInput, id int64) string {
	for _, fs := range in.Night.Fights {
		for _, e := range in.Fights[fs.FightID].Events {
			if e.SpellID == id && e.SpellName != "" && (e.Kind == model.AuraApplied || e.Kind == model.AuraRemoved) {
				return e.SpellName + " (" + strconv.FormatInt(id, 10) + ")"
			}
		}
	}
	return "debuff " + strconv.FormatInt(id, 10)
}

// manaLine is the healer's mana line (scoring 1.10.5 section 13.5): always
// shown on a healer night with a mana part, no points. Recoveries drunk,
// the lowest and the last mana share, the dry time with a recovery ready,
// stock, and any signal officers switched off.
func manaLine(in ExplainInput) string {
	if in.Summary.Role == "healer" && score.ManaAllOff(in.Config) {
		return "Mana: every mana signal turned off by officers." // D9: no part, still named
	}
	counted, _ := countedFights(in)
	used := map[string]int64{}
	var seen, stockKnown bool
	var minPct, lastPct, readyMs int64
	var off string
	for _, fs := range in.Night.Fights {
		if counted[fs.FightID] == nil || fs.Role != "healer" {
			continue
		}
		for _, p := range fs.Parts {
			if p.Name != "mana" {
				continue
			}
			c := p.Evidence.Counts
			for _, r := range in.Config.Healers.ManaRecovery {
				used[r.ID] += c["used."+r.ID]
			}
			if _, ok := c["mana_min_pct"]; ok {
				if !seen || c["mana_min_pct"] < minPct {
					minPct = c["mana_min_pct"]
				}
				seen, lastPct = true, c["mana_last_pct"]
			}
			readyMs += c["dry_ready_ms"]
			stockKnown = stockKnown || c["stock_known"] == 1
			if strings.Contains(p.Evidence.Text, "turned off by officers") {
				off = strings.ToLower(p.Evidence.Text[:1]) + strings.TrimSuffix(p.Evidence.Text[1:], ".")
			}
		}
	}
	if !seen && off == "" && len(used) == 0 {
		return ""
	}
	var drunk []string
	for _, r := range in.Config.Healers.ManaRecovery {
		drunk = append(drunk, fmt.Sprintf("%d %s", used[r.ID], plural1(used[r.ID], r.Name)))
	}
	line := "Mana: " + strings.Join(drunk, ", ")
	if seen {
		line += fmt.Sprintf("; lowest %d%%, finished %d%%", minPct, lastPct)
	}
	if readyMs > 0 {
		line += fmt.Sprintf("; dry for %d s with a recovery ready", readyMs/int64(time.Second/time.Millisecond))
	}
	if !stockKnown {
		line += "; stock unknown"
	}
	if off != "" {
		line += "; " + off
	}
	return line + "."
}

func plural1(n int64, name string) string {
	if n == 1 {
		return name
	}
	return name + "s"
}
