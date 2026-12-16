package score

import (
	"math/big"
	"slices"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// tankMechanicsWeights drops boss_swings, which never applies to a tank, and
// scales the other mechanics measures back to the full weight (1.9.11 C1):
// a tank's coverage counts only the measures that apply to the role, and the
// score (a weighted mean of the same measures) does not move.
func tankMechanicsWeights(weights map[string]*big.Rat) map[string]*big.Rat {
	all, applicable := integer(0), integer(0)
	for name, w := range weights {
		all = add(all, w)
		if name != "boss_swings" {
			applicable = add(applicable, w)
		}
	}
	if applicable.Sign() <= 0 || weights["boss_swings"] == nil {
		return weights
	}
	out := make(map[string]*big.Rat, len(weights))
	for name, w := range weights {
		if name != "boss_swings" {
			out[name] = div(mul(w, all), applicable)
		}
	}
	return out
}

// mechanicsInput is a built mechanics part's measures before weighting, kept
// so a W3 tank pull can add the night's survival measures at Result.
type mechanicsInput struct {
	measures  []measure
	weights   map[string]*big.Rat
	counts    map[string]int64
	at        []int64
	encounter int64
}

// mechanics builds the mechanics part; raid is a raid run, where a tank's
// coverage leaves out boss_swings (1.9.11 C1). Other runs keep their rule.
func mechanics(f model.Fight, v *playerView, deaths []model.Death, c cfg.Config, raid bool) partResult {
	return mechanicsInputs(f, v, deaths, c, raid).part(c)
}

func mechanicsInputs(f model.Fight, v *playerView, deaths []model.Death, c cfg.Config, raid bool) mechanicsInput {
	counts := map[string]int64{"owned_deaths": 0, "unresolved_deaths": 0, "boss_swings_taken": 0}
	var at []int64
	severity := integer(0)
	d := duration(f)
	for _, death := range deaths {
		if death.FightID != f.ID {
			continue
		}
		if death.Player.ID == v.actor.ID && death.Cause == model.CauseUnresolved {
			counts["unresolved_deaths"]++
		}
		if death.OwnerKind != model.OwnerPlayer || death.Cause == model.CauseUnhealed || death.Cause == model.CauseUnresolved || death.Cause == model.CauseAfterWipe || !slices.Contains(death.Owners, v.actor.Name) {
			continue
		}
		counts["owned_deaths"]++
		elapsed := min(max(int64(0), death.TimeMs-f.StartMs), d.V)
		at = append(at, max(int64(0), death.TimeMs-f.StartMs))
		severity = add(severity, sub(integer(1), div(integer(elapsed), mul(integer(2), integer(d.V)))))
	}
	for _, e := range f.Events {
		if e.Kind == model.Damage && e.Stream == model.SwingLanded && e.Dst.ID == v.actor.ID && slices.Contains(f.BossUnits, e.Src.ID) {
			counts["boss_swings_taken"]++
		}
	}
	counts["death_severity_num"], counts["death_severity_den"] = severity.Num().Int64(), severity.Denom().Int64()
	rule, _ := c.Encounter(f.EncounterID)
	measures := []measure{{"deaths", nil}, {"avoidable", avoidable(f, v, rule, c, counts)}}
	if penalty, ok := c.Scoring.CountPenalties["owned_death"]; ok && d.Present && d.V > 0 {
		measures[0].value = clamp(sub(decimal(c.Scoring.CountStartScore), mul(decimal(penalty), severity)))
	}
	if v.role != "tank" {
		// Aggro is priced per episode, not per swing (aggroEpisodes).
		m := measure{"boss_swings", nil}
		episodes := aggroEpisodes(f, v, rule, deaths, c)
		if episodes > 0 { // emitted like boss_swings_taken: only when there is one
			counts["aggro_episodes"] = episodes
		}
		if penalty, ok := c.Scoring.CountPenalties["aggro_episode"]; ok {
			m.value = clamp(sub(decimal(c.Scoring.CountStartScore), mul(decimal(penalty), integer(episodes))))
		}
		measures = append(measures, m)
	}
	weights := exactWeights(c.Scoring.MeasureWeights["mechanics"])
	if v.role == "tank" && raid {
		weights = tankMechanicsWeights(weights)
	}
	return mechanicsInput{measures: measures, weights: weights, counts: counts, at: at, encounter: f.EncounterID}
}

// part weights the measures into the mechanics part. It copies counts, so a
// kept input can build the part again.
func (in mechanicsInput) part(c cfg.Config) partResult {
	counts := make(map[string]int64, len(in.counts)+4)
	for k, v := range in.counts {
		counts[k] = v
	}
	at := slices.Clone(in.at)
	p := makePartExact("mechanics", in.measures, in.weights, counts, c)
	sort.Slice(at, func(i, j int) bool { return at[i] < at[j] })
	if len(at) > 20 {
		at = at[:20]
	}
	p.Evidence.AtMs = at
	if lines := OfficerAvoidableExplanations(in.encounter, counts, c); len(lines) > 0 {
		p.Evidence.Text = officerEvidenceSummary(lines)
	}
	return p
}
func utility(f model.Fight, v *playerView, c cfg.Config) partResult {
	counts := map[string]int64{"interrupts": 0, "dispels": 0}
	for _, e := range f.Events {
		if owner(f, e.Src.ID) == v.actor.ID {
			if e.Kind == model.Interrupt {
				counts["interrupts"]++
			}
			if e.Kind == model.Dispel {
				counts["dispels"]++
			}
		}
	}
	return makePart("utility", nil, c.Scoring.MeasureWeights["utility"], counts, c)
}
