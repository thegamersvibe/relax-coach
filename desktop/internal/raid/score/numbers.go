package score

import (
	"math/big"
	"strconv"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Config numbers are interpreted as their decimal spelling, not binary floats.
// All interpolation, weighting and half-away rounding after this boundary is
// rational/integer arithmetic. Never mutate a caller's Rat.
func integer(n int64) *big.Rat { return new(big.Rat).SetInt64(n) }
func decimal(n float64) *big.Rat {
	r, _ := new(big.Rat).SetString(strconv.FormatFloat(n, 'f', -1, 64))
	return r
}
func add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func div(a, b *big.Rat) *big.Rat {
	if b.Sign() == 0 {
		return integer(0)
	}
	return new(big.Rat).Quo(a, b)
}
func sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func clamp(a *big.Rat) *big.Rat {
	if a.Sign() < 0 {
		return integer(0)
	}
	if a.Cmp(integer(100)) > 0 {
		return integer(100)
	}
	return a
}
func round(a *big.Rat) int64 {
	n := new(big.Int).Abs(a.Num())
	q, rem := new(big.Int), new(big.Int)
	q.QuoRem(n, a.Denom(), rem)
	if new(big.Int).Mul(rem, big.NewInt(2)).Cmp(a.Denom()) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if a.Sign() < 0 {
		q.Neg(q)
	}
	return q.Int64()
}
func points(a *big.Rat, c cfg.Config) model.Opt {
	if a == nil || c.Scoring.RoundingStep == nil {
		return model.Opt{}
	}
	step := decimal(*c.Scoring.RoundingStep)
	if step.Sign() <= 0 {
		return model.Opt{}
	}
	quantized := mul(integer(round(div(clamp(a), step))), step)
	return model.Some(round(mul(clamp(quantized), integer(10))))
}

// partResult keeps exact measured weight private until fight/night aggregation.
// Only the floored coverage and rounded part score cross the model boundary.
type partResult struct {
	model.Part
	coverage *big.Rat
	// share is the part of the part's role weight left in the coverage
	// denominator when a measure the log cannot hold leaves it (see
	// withoutAbsent); nil keeps the whole weight.
	share *big.Rat
	// measured and weighted are the part's exact measured weight and its
	// weighted points, kept even below one hundredth so that withoutAbsent
	// can decide after removing absent weight.
	measured, weighted *big.Rat
	// Set only when this row used an external spec+boss baseline cell
	// with at least 15 entries; a profile or role-peer baseline is not one.
	specBaselineApplied bool
	// notApplicable: a DRUID.feral output on an unclear-form pull (N3). It
	// leaves the denominator exactly like a not-built part.
	notApplicable bool
	// addOnly: a healer's kept Utility (R1). It joins the fight score but not
	// the coverage basis, so it never changes the fight's coverage, scored
	// state, night weight, provisional status or rank threshold.
	addOnly bool
	// utility is what a built Utility chose from, for scoring the row again.
	utility *utilityChoice
	// recovered is a mana part's score with every dry episode answered, for
	// Cost; absent without a measured dry episode.
	recovered model.Opt
}

func floor(a *big.Rat) int {
	return int(new(big.Int).Quo(a.Num(), a.Denom()).Int64())
}

type measure struct {
	name  string
	value *big.Rat
}

func makePart(name string, measures []measure, weights map[string]float64, counts map[string]int64, c cfg.Config) partResult {
	return makePartExact(name, measures, exactWeights(weights), counts, c)
}

// enabledWeights drops the sub-measures officers switched off from a part's
// weight base and scales the rest to the same total (D8, second opinion
// #8b), so the part keeps its full influence. An enabled measure with no
// data still lowers the part's coverage, as before.
func enabledWeights(weights map[string]float64, off func(string) bool) map[string]*big.Rat {
	return enabledWeightsExact(exactWeights(weights), off)
}

func enabledWeightsExact(weights map[string]*big.Rat, off func(string) bool) map[string]*big.Rat {
	total, on := integer(0), integer(0)
	for k, w := range weights {
		total = add(total, w)
		if !off(k) {
			on = add(on, w)
		}
	}
	out := make(map[string]*big.Rat, len(weights))
	if on.Sign() <= 0 {
		return out
	}
	for k, w := range weights {
		if !off(k) {
			out[k] = div(mul(w, total), on)
		}
	}
	return out
}

func exactWeights(weights map[string]float64) map[string]*big.Rat {
	exact := make(map[string]*big.Rat, len(weights))
	for key, value := range weights {
		exact[key] = decimal(value)
	}
	return exact
}

// Decimal shares must cross into integer rationals before scaling by 100.
func makePartExact(name string, measures []measure, weights map[string]*big.Rat, counts map[string]int64, c cfg.Config) partResult {
	p := partResult{Part: model.Part{Name: name, NotBuilt: len(weights) == 0, Evidence: model.Evidence{Text: "Measured values only; unavailable measures are excluded.", Counts: counts}}, coverage: integer(0)}
	total, weighted := integer(0), integer(0)
	for _, m := range measures {
		p.Evidence.Counts["measured."+m.name] = 0
		v := points(m.value, c)
		w := weights[m.name]
		if !v.Present || w == nil || w.Sign() <= 0 {
			continue
		}
		p.Evidence.Counts["measured."+m.name] = 1
		p.Evidence.Counts["points_tenths."+m.name] = v.V
		total = add(total, w)
		weighted = add(weighted, mul(w, clamp(m.value)))
	}
	p.measured, p.weighted = total, weighted
	// A measured part must be representable with coverage 1..100. Below one
	// hundredth it remains unmeasured, rather than rounding evidence upward.
	if total.Cmp(integer(1)) >= 0 {
		p.coverage = total
		p.Coverage = floor(total)
		p.Tenths = points(div(weighted, total), c)
	}
	return p
}

func partWeights(role string, c cfg.Config) map[string]float64 {
	var w cfg.PartWeights
	switch role {
	case "dps":
		w = c.Scoring.Weights.DPS
	case "healer":
		w = c.Scoring.Weights.Healer
	case "tank":
		w = c.Scoring.Weights.Tank
	}
	return map[string]float64{"output": w.Output, "activity": w.Activity, "mechanics": w.Mechanics, "utility": w.Utility, "preparation": w.Preparation, "mana": w.Mana}
}

func combine(parts []partResult, weights map[string]float64, c cfg.Config) (model.Opt, int, *big.Rat) {
	measured, weighted, available := integer(0), integer(0), integer(0)
	// covered is the measured weight of the coverage basis: every part but
	// an add-only Utility (R1).
	covered := integer(0)
	for _, p := range parts {
		if p.NotBuilt || p.notApplicable {
			continue
		}
		weight := decimal(weights[p.Name])
		if p.share != nil {
			weight = mul(weight, p.share)
		}
		if !p.addOnly {
			available = add(available, weight)
		}
		if !p.Tenths.Present {
			continue
		}
		w := mul(weight, div(p.coverage, integer(100)))
		measured = add(measured, w)
		weighted = add(weighted, mul(w, div(integer(p.Tenths.V), integer(10))))
		if !p.addOnly {
			covered = add(covered, w)
		}
	}
	exact := mul(div(covered, available), integer(100))
	coverage := floor(exact)
	if !enough(exact, c.Scoring.Confidence.ProvisionalMinCoverage) || covered.Sign() == 0 {
		return model.Opt{}, coverage, exact
	}
	return points(div(weighted, measured), c), coverage, exact
}
