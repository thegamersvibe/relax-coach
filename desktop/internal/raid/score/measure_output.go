package score

import (
	"math/big"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func median(values []*big.Rat) *big.Rat {
	if len(values) == 0 {
		return nil
	}
	sort.Slice(values, func(i, j int) bool { return values[i].Cmp(values[j]) < 0 })
	n := len(values)
	if n%2 == 1 {
		return values[n/2]
	}
	return div(add(values[n/2-1], values[n/2]), integer(2))
}
func ratioPoints(r *big.Rat, c cfg.Config) *big.Rat {
	ps := c.Scoring.RatioPoints
	if len(ps) == 0 {
		return nil
	}
	if r.Cmp(decimal(ps[0].Ratio)) <= 0 {
		return decimal(ps[0].Score)
	}
	for i := 1; i < len(ps); i++ {
		hi, lo := ps[i], ps[i-1]
		if r.Cmp(decimal(hi.Ratio)) <= 0 {
			fraction := div(sub(r, decimal(lo.Ratio)), sub(decimal(hi.Ratio), decimal(lo.Ratio)))
			return add(decimal(lo.Score), mul(fraction, sub(decimal(hi.Score), decimal(lo.Score))))
		}
	}
	return decimal(ps[len(ps)-1].Score)
}
func roleRatio(v *playerView, all map[string]*playerView, value func(*playerView) *big.Rat, c cfg.Config) (*big.Rat, int, *big.Rat) {
	var peers []*big.Rat
	for _, p := range all {
		if p.role == v.role && p.aliveMs > 0 && p.observed && !p.offTank {
			if x := value(p); x != nil {
				peers = append(peers, x)
			}
		}
	}
	n := len(peers)
	base := median(peers)
	if n < c.Scoring.Confidence.MinMeasurablePlayers || base == nil || base.Sign() <= 0 || v.aliveMs <= 0 {
		return nil, n, base
	}
	x := value(v)
	if x == nil {
		return nil, n, base
	}
	return ratioPoints(div(x, base), c), n, base
}

// output is the output part. A DRUID.feral player on a boss kill (with a
// snapshot) gets his outside cell from his form time (druid_form.go) and the
// form time as evidence. On a pull where his form is unclear his output is
// not applicable (N3): no points, no peer fallback, no cell, and it leaves the
// weight like a not-built part (combine); only the form time is evidence.
func output(f model.Fight, v *playerView, all map[string]*playerView, deaths []model.Death, c cfg.Config, absorbEvidence, warcraftLogs, raid bool) partResult {
	form, isDruid := druidForm(f, v.actor.ID, c)
	if isDruid && form.profile == "" {
		counts := map[string]int64{}
		form.counts(counts)
		return partResult{Part: model.Part{Name: "output", Evidence: model.Evidence{Text: model.OutputFormUnclear, Counts: counts}}, coverage: integer(0), notApplicable: true}
	}
	p := outputFor(f, v, all, deaths, c, absorbEvidence, warcraftLogs, raid, lookupProfile(f, v.actor.ID, form, isDruid))
	if isDruid {
		if p.Evidence.Counts == nil {
			p.Evidence.Counts = map[string]int64{}
		}
		form.counts(p.Evidence.Counts)
	}
	return p
}

func outputFor(f model.Fight, v *playerView, all map[string]*playerView, deaths []model.Death, c cfg.Config, absorbEvidence, warcraftLogs, raid bool, profile string) partResult {
	if p, ok := foreverOutput(f, v, c, absorbEvidence, warcraftLogs, profile); ok {
		return p
	}
	if v.role == "healer" {
		return healerOutput(f, v, all, deaths, c, raid)
	}
	all = damagePeers(f, v, all, c, absorbEvidence, warcraftLogs)
	counts := map[string]int64{"boss_damage": v.damage, "alive_ms": v.aliveMs, "fight_ms": v.fightMs}
	value, n, base := roleRatio(v, all, func(p *playerView) *big.Rat {
		if p.uncalibrated {
			return nil
		}
		// Whole pull (scoring 1.8.0): damage per millisecond of the fight.
		// fightMs is positive here because roleRatio only asks players alive
		// in the pull (p.aliveMs > 0 for peers, v.aliveMs > 0 for the player),
		// and time alive never exceeds the pull's length.
		return div(integer(p.damage), integer(p.fightMs))
	}, c)
	p := makePart("output", []measure{{"boss_damage", value}}, c.Scoring.MeasureWeights["output"], counts, c)
	counts["baseline_players"] = int64(n)
	if base != nil {
		counts["baseline_damage_num"] = base.Num().Int64()
		counts["baseline_damage_den"] = base.Denom().Int64()
	}
	if p.Tenths.Present {
		p.Baseline = "role"
		p.Provisional = n < c.Scoring.Confidence.MinBaselinePlayers
	}
	return withoutPeer(p, v, all, raid)
}

// An outside damage row compares standard damage, not boss damage. Leave
// it out of both the role median and its no-peer check, never Activity.
// Use the actual comparison, not cell presence: a disabled source or an
// empty death window falls back to the role method. Don't depend on which
// player is scored first.
func damagePeers(f model.Fight, v *playerView, all map[string]*playerView, c cfg.Config, absorbEvidence, warcraftLogs bool) map[string]*playerView {
	if !f.Boss || f.Success != model.Some(1) || c.Forever == nil {
		return all
	}
	peers := make(map[string]*playerView)
	for id, p := range all {
		if p.role != v.role || p.offTank || !p.observed || p.aliveMs <= 0 {
			continue
		}
		if p.outside == nil {
			form, druid := druidForm(f, id, c)
			foreverOutput(f, p, c, absorbEvidence, warcraftLogs, lookupProfile(f, id, form, druid))
		}
		if !p.outside.Tenths.Present {
			peers[id] = p
		}
	}
	return peers
}
