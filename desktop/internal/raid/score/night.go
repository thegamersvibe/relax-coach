package score

import (
	"math/big"
	"slices"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

type groupTotal struct{ weight, coverage, scored, points big.Rat }

// nightTotals also records which parts any of its fights measured, so the core
// guard is judged over the whole night rather than by one fight. boss and trash
// hold only fights with every core part measured and give the score; covBoss
// and covTrash hold every fight at its weight, a core-less fight at zero
// coverage, and give the coverage; allBoss and allTrash hold every fight and
// score only a night whose core part no fight measured. droppedBoss counts the
// boss fights that dropped out of the score for a missing core part; it is a
// count, not a weight, so a dropped boss at zero weight (wipe_weight 0) still
// shows the night had boss fights.
//
// allCovBoss, allCovTrash and allCovFarm hold every fight at its coverage
// weight and give a coreless night's coverage, so a boss pull under
// min_coverage_pull_ms gives no coverage there either (E3).
//
// farm, covFarm, allFarm and allCovFarm hold the farm wipes (E3) apart from
// the boss groups, so the cap can scale them together once the night is
// complete.
//
// bossPulls and offTankPulls count the boss rows included and the off-tank
// pulls among them (1.9.12): counts, not weights, like droppedBoss.
type nightTotals struct {
	boss, trash             groupTotal
	covBoss, covTrash       groupTotal
	allBoss, allTrash       groupTotal
	allCovBoss, allCovTrash groupTotal
	farm, covFarm           groupTotal
	allFarm, allCovFarm     groupTotal
	measured                map[string]bool
	droppedBoss             int
	bossPulls, offTankPulls int
}

func (g *groupTotal) scaled(k *big.Rat) groupTotal {
	var out groupTotal
	out.weight.Mul(&g.weight, k)
	out.coverage.Mul(&g.coverage, k)
	out.scored.Mul(&g.scored, k)
	out.points.Mul(&g.points, k)
	return out
}

func (g *groupTotal) plus(o groupTotal) groupTotal {
	var out groupTotal
	out.weight.Add(&g.weight, &o.weight)
	out.coverage.Add(&g.coverage, &o.coverage)
	out.scored.Add(&g.scored, &o.scored)
	out.points.Add(&g.points, &o.points)
	return out
}

// plus is the union of two sets of a player's totals (each group, the
// measured parts and the dropped boss count): the totals include gives for
// both sets of fights, in any order.
func (n *nightTotals) plus(o *nightTotals) nightTotals {
	out := nightTotals{measured: map[string]bool{}, droppedBoss: n.droppedBoss + o.droppedBoss, bossPulls: n.bossPulls + o.bossPulls, offTankPulls: n.offTankPulls + o.offTankPulls}
	for _, g := range []struct{ dst, a, b *groupTotal }{
		{&out.boss, &n.boss, &o.boss}, {&out.trash, &n.trash, &o.trash},
		{&out.covBoss, &n.covBoss, &o.covBoss}, {&out.covTrash, &n.covTrash, &o.covTrash},
		{&out.allBoss, &n.allBoss, &o.allBoss}, {&out.allTrash, &n.allTrash, &o.allTrash},
		{&out.allCovBoss, &n.allCovBoss, &o.allCovBoss}, {&out.allCovTrash, &n.allCovTrash, &o.allCovTrash},
		{&out.farm, &n.farm, &o.farm}, {&out.covFarm, &n.covFarm, &o.covFarm},
		{&out.allFarm, &n.allFarm, &o.allFarm}, {&out.allCovFarm, &n.allCovFarm, &o.allCovFarm},
	} {
		*g.dst = g.a.plus(*g.b)
	}
	for _, m := range []map[string]bool{n.measured, o.measured} {
		for k, v := range m {
			out.measured[k] = out.measured[k] || v
		}
	}
	return out
}

// bossTankPull is a raid boss pull the player tanked (1.9.11 R1).
func bossTankPull(runKind model.RunKind, f model.Fight, fs model.FightScore) bool {
	return runKind == model.RunRaid && f.Boss && fs.Role == "tank"
}

// bossHealerPull is a raid boss pull the player healed (scoring 1.10.4): a
// switch to healer counts in any night role, like a boss pull he tanked.
func bossHealerPull(runKind model.RunKind, f model.Fight, fs model.FightScore) bool {
	return runKind == model.RunRaid && f.Boss && fs.Role == "healer"
}

// inNightRole reports whether a fight row counts in a night role's totals:
// the role's own rows and, on a raid run, every boss pull the player tanked
// when the night role is not tank (1.9.11 R1), every boss pull he
// off-tanked when the night role is not dps (R2) and every boss pull he
// healed when the night role is not healer (1.10.4).
func inNightRole(runKind model.RunKind, f model.Fight, fs model.FightScore, role string) bool {
	return fs.Role == role || role != "" && (role != "tank" && bossTankPull(runKind, f, fs) || role != "dps" && offTankPull(runKind, f, fs) || role != "healer" && bossHealerPull(runKind, f, fs))
}

// offTankPull is a raid boss pull a dps-role player, or since scoring 1.14.0
// one set up as a tank, tanked adds on (1.9.11 R2); like a boss tank pull it
// counts in any night role.
func offTankPull(runKind model.RunKind, f model.Fight, fs model.FightScore) bool {
	return runKind == model.RunRaid && f.Boss && fs.Role != "healer" && slices.Contains(fs.Flags, model.FlagOffTank)
}

// farmScale is the factor that caps farm weight f at the configured share of
// the boss weight o+f: 1 when under the cap, when there is no farm weight, or
// when there is no other boss weight to cap against.
func farmScale(o, f *big.Rat, c cfg.Config) *big.Rat {
	if f.Sign() == 0 || o.Sign() == 0 {
		return integer(1)
	}
	share := decimal(c.Scoring.Night.FarmWipeCap)
	limit := mul(div(share, sub(integer(1), share)), o)
	if f.Cmp(limit) <= 0 {
		return integer(1)
	}
	return div(limit, f)
}

// scoreFarmScale is the farm-wipe cap factor of the fights that give the
// score: over the core-measured boss fights, or over every boss fight on a
// coreless night (result). The score and countedRole both read it.
func (n *nightTotals) scoreFarmScale(coreless bool, c cfg.Config) *big.Rat {
	if coreless {
		return farmScale(&n.allBoss.weight, &n.allFarm.weight, c)
	}
	return farmScale(&n.boss.weight, &n.farm.weight, c)
}

// withFarm merges the capped farm wipes into each boss group.
func (n *nightTotals) withFarm(c cfg.Config) nightTotals {
	out := *n
	out.boss = n.boss.plus(n.farm.scaled(n.scoreFarmScale(false, c)))
	out.covBoss = n.covBoss.plus(n.covFarm.scaled(farmScale(&n.covBoss.weight, &n.covFarm.weight, c)))
	out.allBoss = n.allBoss.plus(n.allFarm.scaled(n.scoreFarmScale(true, c)))
	out.allCovBoss = n.allCovBoss.plus(n.allCovFarm.scaled(farmScale(&n.allCovBoss.weight, &n.allCovFarm.weight, c)))
	out.farm, out.covFarm, out.allFarm, out.allCovFarm = groupTotal{}, groupTotal{}, groupTotal{}, groupTotal{}
	return out
}

func (g *groupTotal) add(w, coverage *big.Rat, fs model.FightScore) {
	g.weight.Add(&g.weight, w)
	covered := mul(w, coverage)
	g.coverage.Add(&g.coverage, covered)
	if fs.Tenths.Present {
		g.scored.Add(&g.scored, covered)
		g.points.Add(&g.points, mul(covered, div(integer(fs.Tenths.V), integer(10))))
	}
}

// recordParts tracks core evidence and reports whether this row survives
// the per-fight core guard. The metadata walk uses the very same predicate.
func (n *nightTotals) recordParts(fs model.FightScore) (kept bool) {
	if n.measured == nil {
		n.measured = map[string]bool{}
	}
	measuredAny := false
	for _, p := range fs.Parts {
		if p.Tenths.Present {
			n.measured[p.Name] = true
			measuredAny = true
		}
	}
	kept = fs.UnrankedReason == "" || !measuredAny
	return kept
}

// setNightMetadata scopes the two model labels without losing any fight
// detail. Result already has the election, Counts decisions and core guard;
// only the boss bit of a fight is needed for the role exceptions.
func (n *Night) setNightMetadata(row *model.NightScore, role string, coreless bool) {
	row.MetadataSkipped = nil
	var seen nightTotals
	for _, fs := range row.Fights {
		f := model.Fight{Boss: n.boss[fs.FightID]}
		if role != "" && n.counts[fs.FightID] && inNightRole(n.runKind, f, fs, role) && (coreless || seen.recordParts(fs)) {
			continue
		}
		if row.MetadataSkipped == nil {
			row.MetadataSkipped = map[string]bool{}
		}
		row.MetadataSkipped[fs.FightID] = true
	}
}

// include adds one fight row and returns its weight (fightWeight, before
// the farm cap) and whether the row carries the core-measured score (kept).
// runKind is the run's label the night is scored with: E3's wipe weights
// and short-pull coverage rule apply to a raid run only (see
// ProgressWeights).
func (n *nightTotals) include(f model.Fight, fs model.FightScore, coverage *big.Rat, farm bool, runKind model.RunKind, c cfg.Config) (w *big.Rat, kept bool) {
	g, cov, all, allCov := &n.trash, &n.covTrash, &n.allTrash, &n.allCovTrash
	if f.Boss {
		g, cov, all, allCov = &n.boss, &n.covBoss, &n.allBoss, &n.allCovBoss
		if farm {
			g, cov, all, allCov = &n.farm, &n.covFarm, &n.allFarm, &n.allCovFarm
		}
	}
	kept = n.recordParts(fs)
	w = fightWeight(f, fs, farm, runKind, c)
	// A boss pull shorter than min_coverage_pull_ms carries no coverage
	// weight: beside a counted boss pull, a very short pull cannot pull a
	// player's coverage under the ranking minimum. A player whose only boss
	// pulls are all that short has no boss data to rank on and stays
	// unranked. Its score weight stays. Raid runs only (E3, #186): a
	// dungeon's short boss pull keeps its coverage weight.
	cw := w
	if d := duration(f); runKind == model.RunRaid && f.Boss && d.Present && d.V < c.Scoring.Night.MinCoveragePullMs {
		cw = integer(0)
	}
	// An off-tank pull (1.9.12) is neutral for coverage: it builds no output
	// or activity, so counting it would push a dps assigned to off-tank under
	// the ranking minimum. Its score weight stays, as for a short pull.
	if f.Boss {
		n.bossPulls++
	}
	if offTankPull(runKind, f, fs) {
		n.offTankPulls++
		cw = integer(0)
	}
	all.add(w, coverage, fs)
	allCov.add(cw, coverage, fs)
	// A fight that measured parts but not its role's core part drops out of
	// the score: no weight or points there. It cannot unrank the night by
	// itself, nor carry the night's score. Its weight stays in the coverage at
	// zero coverage, so the night shows how little of it was measured. A
	// fight that measured nothing (partial, unobserved) keeps its weight at
	// zero coverage in both, as before the core rule.
	if kept {
		g.add(w, coverage, fs)
		cov.add(cw, coverage, fs)
	} else {
		cov.add(cw, integer(0), fs)
		if f.Boss {
			n.droppedBoss++
		}
	}
	return w, kept
}

// countedFight is one fight of a player's night role as the night score
// counted it: Weight is its weight as scored (the kind's weight, the
// short-pull factor and the farm-wipe cap).
type countedFight struct {
	Fight  model.Fight
	Score  model.FightScore
	Weight *big.Rat
	Farm   bool
}

// roleNight is the contributing-fight set of one player's night role, the
// fights the night score reads, in night order: on a night whose core part
// some fight measured, the fights that kept it (include's kept); on a
// coreless night, every fight. Totals is the role's night as include built
// it and FarmScale the cap factor applied to its farm wipes (1 when
// uncapped).
type roleNight struct {
	Fights    []countedFight
	Coreless  bool
	FarmScale *big.Rat
	Totals    nightTotals
}

// countedRole builds a scored night's contributing-fight set for one role in
// one walk, with the score's own selection (include), coreless rule
// (rankReason) and farm-wipe cap (scoreFarmScale). NightContributing and
// NightRoleParts read it, never a selection of their own. byID holds every
// fight of the night; runKind and c are those the night was scored with.
func countedRole(runKind model.RunKind, fights []model.Fight, byID map[string]model.Fight, night model.NightScore, role string, c cfg.Config) roleNight {
	farm := FarmWipes(runKind, fights, c)
	var out roleNight
	type row struct {
		f    countedFight
		kept bool
	}
	var rows []row
	for _, fs := range night.Fights {
		f := byID[fs.FightID]
		if !inNightRole(runKind, f, fs, role) || !Counts(runKind, f, c) {
			continue
		}
		w, kept := out.Totals.include(f, fs, integer(0), farm[f.ID], runKind, c)
		rows = append(rows, row{countedFight{f, fs, w, farm[f.ID]}, kept})
	}
	out.Coreless = out.Totals.rankReason(role, c) != ""
	out.FarmScale = out.Totals.scoreFarmScale(out.Coreless, c)
	for _, r := range rows {
		if !r.kept && !out.Coreless {
			continue
		}
		if r.f.Farm {
			r.f.Weight = mul(r.f.Weight, out.FarmScale)
		}
		out.Fights = append(out.Fights, r.f)
	}
	return out
}

// offTankOnly reports a night whose boss pulls were all off-tank pulls
// (1.9.12): none gives coverage, so there is no boss data to judge its
// coverage on. Result leaves it unranked as not enough measured data, never
// as coverage below the ranking minimum.
func (n *nightTotals) offTankOnly() bool {
	return n.offTankPulls > 0 && n.offTankPulls == n.bossPulls
}

// bossesDropped reports a night whose boss fights all dropped out of the score
// for a missing core part: at least one boss fight dropped out (counted, so a
// zero-weight wipe counts) and no boss fight with weight was kept. Such a night
// gives its score share to the core-measured trash. A night with no boss fight
// at all is not one, nor one whose kept bosses all weigh zero.
func (n *nightTotals) bossesDropped() bool {
	return n.droppedBoss > 0 && n.boss.weight.Sign() == 0 && n.farm.weight.Sign() == 0
}

// result scores the core-measured fights only; its coverage counts every
// fight at its weight, a core-less fight at zero coverage, so a night scored
// from thin core evidence shows that coverage and cannot rank on it. When a
// core part was measured in no fight (coreless), the night keeps a score
// from every fight's measured parts and a coverage from every fight at its
// coverage weight, and is shown unranked with the core reason.
func (n *nightTotals) result(c cfg.Config, coreless bool) (model.Opt, int, *big.Rat) {
	dropped := n.bossesDropped()
	m := n.withFarm(c)
	if coreless {
		return m.score(&m.allBoss, &m.allTrash, &m.allCovBoss, &m.allCovTrash, false, c)
	}
	return m.score(&m.boss, &m.trash, &m.covBoss, &m.covTrash, dropped, c)
}

// score gives the night score of b and t, and the coverage of cb and ct.
func (n *nightTotals) score(b, t, cb, ct *groupTotal, dropped bool, c cfg.Config) (model.Opt, int, *big.Rat) {
	covBoss, covTrash := nightShares(ct.weight.Sign() > 0, c)
	coverage := add(mul(covBoss, div(&cb.coverage, &cb.weight)), mul(covTrash, div(&ct.coverage, &ct.weight)))
	cov := floor(coverage)
	boss, trash := nightShares(t.weight.Sign() > 0, c)
	// Boss fights that all dropped out for a missing core part leave the
	// score to the core-measured trash: their share is not kept as missing
	// evidence, so the score is never dropped (the coverage still counts
	// them). A night with no boss fight at all keeps the boss share.
	if dropped {
		boss, trash = integer(0), integer(1)
	}
	measured := add(mul(boss, div(&b.coverage, &b.weight)), mul(trash, div(&t.coverage, &t.weight)))
	if !enough(measured, c.Scoring.Confidence.ProvisionalMinCoverage) || (b.scored.Sign() == 0 && t.scored.Sign() == 0) {
		return model.Opt{}, cov, coverage
	}
	// An absent group contributes no invented zero score: normalize only its
	// score share, while coverage still exposes any missing boss evidence.
	total, weight := integer(0), integer(0)
	if b.scored.Sign() > 0 {
		total = add(total, mul(boss, div(&b.points, &b.scored)))
		weight = add(weight, boss)
	}
	if t.scored.Sign() > 0 {
		total = add(total, mul(trash, div(&t.points, &t.scored)))
		weight = add(weight, trash)
	}
	if weight.Sign() == 0 {
		return model.Opt{}, cov, coverage
	}
	return points(div(total, weight), c), cov, coverage
}

// nightShares interprets all configured shares as authored decimals, including
// the complement of MinBossShare. Both consumers normalize missing score groups.
func nightShares(hasTrash bool, c cfg.Config) (boss, trash *big.Rat) {
	trash = integer(0)
	if hasTrash {
		trash = decimal(c.Scoring.Night.TrashShare)
		for _, cap := range []*big.Rat{decimal(c.Scoring.Night.MaxTrashShare), sub(integer(1), decimal(c.Scoring.Night.MinBossShare))} {
			if cap.Cmp(trash) < 0 {
				trash = cap
			}
		}
	}
	return sub(integer(1), trash), trash
}

// ProgressWeights reports whether a run weighs its boss wipes by progress
// (scoring 1.8.0 E3, progress_rule "tonight"): a raid run only, as E4's
// drop rule is raid-only. Every other run keeps the flat wipe_weight, has no
// farm wipes and so no farm-wipe cap.
func ProgressWeights(runKind model.RunKind, c cfg.Config) bool {
	return runKind == model.RunRaid && c.Scoring.Night.ProgressRule == "tonight"
}

// fightWeight is shared by score aggregation and the transient comparison.
// When ProgressWeights holds a progress wipe weighs as a kill and a farm
// wipe weighs farm_wipe_weight (before the cap); otherwise ("off", or a
// non-raid run) a wipe weighs wipe_weight.
func fightWeight(f model.Fight, fs model.FightScore, farm bool, runKind model.RunKind, c cfg.Config) *big.Rat {
	w := integer(1)
	if f.Boss {
		w = decimal(c.Scoring.Night.KillWeight)
		if f.Success == model.Some(0) {
			switch {
			case !ProgressWeights(runKind, c):
				w = decimal(c.Scoring.Night.WipeWeight)
			case farm:
				w = decimal(c.Scoring.Night.FarmWipeWeight)
			}
		}
	}
	if slices.Contains(fs.Flags, "lowConfidenceFight") {
		w = mul(w, decimal(c.Scoring.Confidence.ShortFightWeight))
	}
	return w
}

func enough(coverage *big.Rat, threshold float64) bool {
	return coverage.Cmp(mul(decimal(threshold), integer(100))) >= 0
}
func rank(out []model.NightScore, coverage []*big.Rat, c cfg.Config) {
	var eligible []int
	for i, n := range out {
		if n.Tenths.Present && enough(coverage[i], c.Scoring.Confidence.MinCoverage) && out[i].UnrankedReason == "" {
			eligible = append(eligible, i)
		}
	}
	sort.SliceStable(eligible, func(i, j int) bool { return out[eligible[i]].Tenths.V > out[eligible[j]].Tenths.V })
	var r int64
	for i, j := range eligible {
		if i == 0 || out[j].Tenths.V != out[eligible[i-1]].Tenths.V {
			r = int64(i + 1)
		}
		out[j].Rank = model.Some(r)
	}
	for i, n := range out {
		if !n.Tenths.Present && n.UnrankedReason == "" {
			out[i].UnrankedReason = model.ReasonNotEnoughData
		} else if !n.Rank.Present && n.UnrankedReason == "" {
			out[i].UnrankedReason = model.ReasonLowCoverage
		}
	}
}

// FarmWipes lists a raid night's farm wipes under progress_rule "tonight":
// boss wipes of an encounter and difficulty killed earlier in the same night.
// It is empty under "off" and for a non-raid run (ProgressWeights). There is
// no kill history across nights: each night is judged on its own.
func FarmWipes(runKind model.RunKind, fights []model.Fight, c cfg.Config) map[string]bool {
	out := map[string]bool{}
	if !ProgressWeights(runKind, c) {
		return out
	}
	type key struct{ encounter, difficulty int64 }
	firstKill := map[key]int64{}
	for _, f := range fights {
		if !f.Boss || f.Success != model.Some(1) {
			continue
		}
		k := key{f.EncounterID, f.DifficultyID}
		if s, ok := firstKill[k]; !ok || f.StartMs < s {
			firstKill[k] = f.StartMs
		}
	}
	for _, f := range fights {
		if !f.Boss || f.Success != model.Some(0) {
			continue
		}
		if s, ok := firstKill[key{f.EncounterID, f.DifficultyID}]; ok && s < f.StartMs {
			out[f.ID] = true
		}
	}
	return out
}

// Counts reports whether a fight row is in the night score. Under the
// officers' Kills only rule (scoring 1.10.5 section 12) a raid run's boss
// wipes and trash rows are not: every walk that builds the night (its score,
// coverage, core rule, dropped-boss fallback, farm cap and contributing set)
// starts here, and so do the night-role election, tank eligibility, W3
// survival pooling, the night Baseline and the page's player evidence. Only
// a confirmed kill (Success == 1) counts: a boss pull with an unknown
// outcome is not a kill under this rule.
func Counts(runKind model.RunKind, f model.Fight, c cfg.Config) bool {
	return !c.Scoring.Night.KillsOnly || runKind != model.RunRaid || f.Boss && f.Success == model.Some(1)
}
