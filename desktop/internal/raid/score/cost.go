package score

import (
	"math/big"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Mistake is what the advice asks the scorer to take out of a player's night:
// his hits by avoidable abilities, the carrier splash charged to him, his
// aggro episodes, everything missing from his preparation, or the mana
// recoveries he did not use when he ran dry.
type Mistake struct {
	Spells                   []int64
	Splash, Aggro, Prep, Dry bool
}

// costRow is one player's pull as it was scored, kept so Cost can score it
// again without a mistake. parts is nil when nothing was measured there.
type costRow struct {
	f        *model.Fight // without events, shared by the pull's players
	fs       model.FightScore
	parts    []partResult
	mech     mechanicsInput
	coverage *big.Rat
}

// publishedNight is what Result gave a player.
type publishedNight struct {
	role   string
	tenths model.Opt
}

// avoidTerms are the amounts avoidable subtracts from the start score: the
// weighted damage by ability over maxHP, and the carrier splash.
type avoidTerms struct {
	start, perMax, splash *big.Rat
	taken                 map[int64]*big.Rat
	maxHP                 int64
}

// without is the avoidable measure without m. The sum is clamped, as in
// avoidable: two hits that each empty the measure cost nothing alone.
func (a *avoidTerms) without(m Mistake) *big.Rat {
	v := a.start
	for id, t := range a.taken {
		if !slices.Contains(m.Spells, id) {
			v = sub(v, mul(a.perMax, div(t, integer(a.maxHP))))
		}
	}
	if a.splash != nil && !m.Splash {
		v = sub(v, a.splash)
	}
	return clamp(v)
}

// utilityChoice is a Utility part's base (not counted) and what it was built
// from. Whether Utility counts depends on the pull's other parts, so a row
// scored again chooses again.
type utilityChoice struct {
	base, built partResult
	prior       *partResult // the healer's Utility without helper evidence
}

func (u *utilityChoice) apply(parts []partResult, i int, weights map[string]float64, c cfg.Config) []partResult {
	parts = slices.Clone(parts)
	parts[i] = u.base
	var with []partResult
	if u.prior != nil {
		with = keepUtility(slices.Clone(parts), i, *u.prior, weights, c)
	}
	out := keepUtility(parts, i, u.built, weights, c)
	if u.prior != nil {
		x, _, _ := combine(with, weights, c)
		y, _, _ := combine(out, weights, c)
		if x.V > y.V {
			out = with
		}
	}
	out[i].utility = u
	return out
}

// Cost is how many tenths higher the player's night score would be without m:
// his kept pulls scored again by the scorer's own steps, minus the published
// score. It changes no score. Absent before Result and for a player without a
// night score. A death that followed a removed hit stays.
func (n *Night) Cost(playerID string, m Mistake) model.Opt {
	i, ok := n.index[playerID]
	if !ok || n.published == nil || !n.published[i].tenths.Present {
		return model.Opt{}
	}
	c, night := n.c, n.published[i]
	var totals nightTotals
	for _, r := range n.costRows[i] {
		// A tied election has no night role: its score reads every pull.
		if !Counts(n.runKind, *r.f, c) || night.role != "" && !inNightRole(n.runKind, *r.f, r.fs, night.role) {
			continue
		}
		fs, coverage := r.fs, r.coverage
		if r.parts != nil {
			fs, coverage = r.without(m, c)
		}
		totals.include(*r.f, fs, coverage, n.farm[r.f.ID], n.runKind, c)
	}
	t, _, _ := totals.result(c, totals.rankReason(night.role, c) != "")
	if !t.Present {
		return model.Opt{}
	}
	return model.Some(t.V - night.tenths.V)
}

// without scores the row again without m.
func (r costRow) without(m Mistake, c cfg.Config) (model.FightScore, *big.Rat) {
	full := clamp(decimal(c.Scoring.CountStartScore))
	mech := r.mech
	mech.measures = slices.Clone(mech.measures)
	for k, x := range mech.measures {
		switch {
		case x.value == nil:
		case x.name == "avoidable":
			mech.measures[k].value = mech.avoid.without(m)
		case x.name == "boss_swings" && m.Aggro:
			mech.measures[k].value = full
		}
	}
	parts, weights := slices.Clone(r.parts), partWeights(r.fs.Role, c)
	for k, p := range parts {
		switch {
		case p.Name == "mechanics":
			parts[k] = mech.part(c)
		case p.Name == "preparation" && m.Prep && p.Tenths.Present:
			parts[k].Tenths = points(full, c)
		case m.Dry && p.recovered.Present:
			parts[k].Tenths = p.recovered
		}
	}
	for k, p := range parts {
		if p.utility != nil {
			parts = p.utility.apply(parts, k, weights, c)
			break
		}
	}
	fs := r.fs
	var coverage *big.Rat
	fs.Tenths, fs.Coverage, coverage = combine(parts, weights, c)
	fs.Parts = make([]model.Part, len(parts))
	for k, p := range parts {
		fs.Parts[k] = p.Part
	}
	return fs, coverage
}
