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
// hold only fights with every core part measured; allBoss and allTrash hold
// every fight and score only a night whose core part no fight measured.
type nightTotals struct {
	boss, trash       groupTotal
	allBoss, allTrash groupTotal
	measured          map[string]bool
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

func (n *nightTotals) include(f model.Fight, fs model.FightScore, coverage *big.Rat, c cfg.Config) {
	g, all := &n.trash, &n.allTrash
	if f.Boss {
		g, all = &n.boss, &n.allBoss
	}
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
	w := fightWeight(f, fs, c)
	all.add(w, coverage, fs)
	// A fight that measured parts but not its role's core part drops out of
	// the core-measured totals: no weight, coverage or points. It cannot
	// unrank the night by itself, nor carry the night's score. A fight that
	// measured nothing (partial, unobserved) keeps its weight at zero
	// coverage, as before the core rule.
	if fs.UnrankedReason == "" || !measuredAny {
		g.add(w, coverage, fs)
	}
}

// result scores the core-measured fights only. When a core part was measured
// in no fight (coreless), the night keeps a score from every fight's measured
// parts and is shown unranked with the core reason.
func (n *nightTotals) result(c cfg.Config, coreless bool) (model.Opt, int, *big.Rat) {
	b, t := &n.boss, &n.trash
	if coreless {
		b, t = &n.allBoss, &n.allTrash
	}
	boss, trash := nightShares(t.weight.Sign() > 0, c)
	// Boss fights that all dropped out for a missing core part leave the
	// night to the core-measured trash: their share is not kept as missing
	// evidence. A night with no boss fight at all keeps the boss share.
	if b.weight.Sign() == 0 && n.allBoss.weight.Sign() > 0 {
		boss, trash = integer(0), integer(1)
	}
	coverage := add(mul(boss, div(&b.coverage, &b.weight)), mul(trash, div(&t.coverage, &t.weight)))
	cov := floor(coverage)
	if !enough(coverage, c.Scoring.Confidence.ProvisionalMinCoverage) || (b.scored.Sign() == 0 && t.scored.Sign() == 0) {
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

// fightWeight is shared by score aggregation and the transient comparison.
func fightWeight(f model.Fight, fs model.FightScore, c cfg.Config) *big.Rat {
	w := integer(1)
	if f.Boss {
		w = decimal(c.Scoring.Night.KillWeight)
		if f.Success == model.Some(0) {
			w = decimal(c.Scoring.Night.WipeWeight)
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
