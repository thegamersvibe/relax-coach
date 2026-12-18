package score

import (
	"math/big"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func lowHealthHealing(f model.Fight, all map[string]*playerView, c cfg.Config) {
	if c.Scoring.Healer.LowHealthFraction == nil {
		return
	}
	low := map[string]bool{}
	end := HealingCreditEndMs(f)
	for _, e := range ordered(f.Events) {
		// The preceding sample describes the target before the heal, not the
		// heal's own post-event HP. Never borrow the source's advanced block.
		// Healing after combat ends (HealingCreditEndMs) is not credited.
		if low[e.Dst.ID] && all[e.Dst.ID] != nil && e.TimeMs <= end {
			id, amount := owner(f, e.Src.ID), int64(0)
			switch e.Kind {
			case model.Heal:
				amount = effective(e.Amount, e.Overheal)
			case model.Absorb:
				id = owner(f, e.Caster.ID)
				amount = effective(e.Amount, model.Opt{})
			}
			if v := all[id]; v != nil && v.role == "healer" {
				v.lowHealing += amount
			}
		}
		if all[e.InfoUnit] != nil && e.HP.Present && e.HPMax.Present && e.HPMax.V > 0 {
			low[e.InfoUnit] = integer(e.HP.V).Cmp(mul(integer(e.HPMax.V), decimal(*c.Scoring.Healer.LowHealthFraction))) <= 0
		}
	}
}
func healerOutput(f model.Fight, v *playerView, all map[string]*playerView, deaths []model.Death, c cfg.Config, raid bool) partResult {
	// The individual measure (scoring 1.10.5): answered healing (heals that
	// answered damage debt plus consumed absorbs, answeredHealing), or the
	// 1.10.4 low-health healing when the method is low_health. Both stay
	// evidence either way.
	lowHealth := c.Scoring.Healer.OutputMethod == cfg.OutputLowHealth
	own := func(p *playerView) int64 {
		if lowHealth {
			return p.lowHealing
		}
		return p.answered + p.answeredAbsorb
	}
	n, total, lowTotal, answeredTotal := 0, int64(0), int64(0), int64(0)
	for _, p := range all {
		if p.role == "healer" && p.aliveMs > 0 && p.observed && !p.uncalibrated {
			n++
			total += own(p)
			lowTotal += p.lowHealing
			answeredTotal += p.answered + p.answeredAbsorb
		}
	}
	// v is already a roster member. Exact owner names must identify only its
	// ID across the entire roster, not just the measured/living healer subset.
	ownerUnique := v.actor.Name != ""
	for _, p := range f.Players {
		if p.Name == v.actor.Name && p.ID != v.actor.ID {
			ownerUnique = false
			break
		}
	}
	unhealed := int64(0)
	for _, d := range deaths {
		if ownerUnique && d.FightID == f.ID && d.Cause == model.CauseUnhealed && d.OwnerKind == model.OwnerHealers && slices.Contains(d.Owners, v.actor.Name) {
			unhealed++
		}
	}
	// D7 (plan T7): team charge off excludes the team measure (absent,
	// never 100); Output is then the individual measure (enabledWeights).
	team := decimal(c.Scoring.CountStartScore)
	if c.Scoring.Healer.TeamChargeOff {
		team = nil
	}
	charged := unhealed > 0 && !c.Scoring.Healer.TeamChargeOff
	if charged {
		team = decimal(c.Scoring.Healer.UnhealedTeamScore)
	}
	var individual *big.Rat
	if n >= c.Scoring.Confidence.MinMeasurablePlayers && total > 0 && (!lowHealth || c.Scoring.Healer.LowHealthFraction != nil) {
		individual = ratioPoints(div(mul(integer(own(v)), integer(int64(n))), integer(total)), c)
	}
	if v.aliveMs <= 0 || v.uncalibrated {
		team = nil
		individual = nil
	}
	counts := map[string]int64{"alive_ms": v.aliveMs, "low_health_effective": v.lowHealing, "team_low_health_effective": lowTotal, "baseline_players": int64(n), "unhealed_deaths": unhealed,
		"answered_effective": v.answered, "answered_absorb": v.answeredAbsorb, "team_answered": answeredTotal, "self_answered": v.selfAnswered}
	weights := map[string]*big.Rat{"healer_team": mul(decimal(c.Scoring.Healer.TeamShare), integer(100)), "healer_individual": mul(decimal(c.Scoring.Healer.IndividualShare), integer(100))}
	if c.Scoring.Healer.TeamChargeOff {
		weights = enabledWeightsExact(weights, func(m string) bool { return m == "healer_team" })
	}
	p := makePartExact("output", []measure{{"healer_team", team}, {"healer_individual", individual}}, weights, counts, c)
	// 1.9.11 C2: with no other healer on a raid pull the individual measure
	// (low-health healing against the other healers) has no one to compare
	// with and leaves the part (the share of an absent preparation measure);
	// the team measure is not peer-relative and keeps its weight.
	if raid && !hasRolePeer(v, all) && team != nil && individual == nil {
		left := weights["healer_team"]
		p.share = div(left, add(left, weights["healer_individual"]))
		p.coverage, p.Coverage, p.Tenths = integer(0), 0, model.Opt{}
		if exact := clamp(mul(div(p.measured, left), integer(100))); exact.Cmp(integer(1)) >= 0 {
			p.coverage = exact
			p.Coverage = floor(exact)
			p.Tenths = points(div(p.weighted, p.measured), c)
		}
	}
	if p.Tenths.Present {
		p.Baseline = "role"
		p.Provisional = n < c.Scoring.Confidence.MinBaselinePlayers
		if charged {
			p.Tenths.V = min(p.Tenths.V, points(decimal(c.Scoring.Healer.UnhealedOutputCap), c).V)
		}
	}
	if c.Scoring.Healer.TeamChargeOff {
		p.Evidence.Counts["team_charge_off"] = 1
		p.Evidence.Text = "Team charge turned off by officers."
	}
	return p
}
