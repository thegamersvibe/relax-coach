package score

import (
	"errors"
	"math/big"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// NightSummary is a transient comparison input, not a new stored score. Parts
// are exact points (not tenths), owned by the caller; absent means unmeasured.
// Role is the same elected night role the score uses; Split means that election
// tied ("role varies"); no role rows at all is no data.
type NightSummary struct {
	Role          string
	Split         bool
	Parts         map[string]*big.Rat
	ExcludedParts []string
	// UtilityRejected records an explicit add-only rejection on a counted pull.
	UtilityRejected bool
	// UnweightedParts were measured, but only on rows with no night weight.
	UnweightedParts map[string]bool
}

// NightRoleParts summarizes one player's fight scores using the original fight
// metadata for comparison and the officer page's night table. The caller supplies
// the same run kind (fights.Run.Kind, as given to NewNight) and configuration
// used for scoring; exact parts are rounded only for display.
func NightRoleParts(runKind model.RunKind, fights []model.Fight, night model.NightScore, c cfg.Config) (NightSummary, error) {
	c = c.Snapshot()
	out := NightSummary{Parts: map[string]*big.Rat{}}
	byID := map[string]model.Fight{}
	for _, f := range fights {
		byID[f.ID] = f
	}
	for _, fs := range night.Fights {
		if _, ok := byID[fs.FightID]; !ok {
			return NightSummary{}, errors.New("score: night summary requires original fight metadata")
		}
	}
	// The page shows the role the night was scored as, never a second election.
	counts := func(id string) bool { return Counts(runKind, byID[id], c) }
	out.Role, out.Split = electNightRole(night.Fights, func(id string) bool { return byID[id].Boss }, counts)
	if out.Role == "" {
		return out, nil
	}
	// The table reads the score's own contributing-fight set (countedRole):
	// a fight lacking a core part is left out unless no fight of the role
	// measured that part, and farm wipes carry the score's cap factor.
	set := countedRole(runKind, fights, byID, night, out.Role, c)
	sums := map[string]*nightTotals{}
	for _, cf := range set.Fights {
		f, fs, w := cf.Fight, cf.Score, cf.Weight
		out.ExcludedParts = append(out.ExcludedParts, fs.ExcludedParts()...)
		for _, p := range fs.Parts {
			if p.Name == "utility" && p.Evidence.Counts["utility_not_counted.lowered"] == 1 {
				out.UtilityRejected = true
			}
			if !p.Tenths.Present {
				continue
			}
			if sums[p.Name] == nil {
				sums[p.Name] = &nightTotals{}
			}
			g := &sums[p.Name].trash
			if f.Boss {
				g = &sums[p.Name].boss
			}
			g.weight.Add(&g.weight, w)
			g.points.Add(&g.points, mul(w, div(integer(p.Tenths.V), integer(10))))
		}
	}
	// The shares follow the score: when the night's bosses all dropped out
	// for a missing core part, the trash carries the whole table, as it
	// carries the whole score, even under a zero trash share.
	dropped := !set.Coreless && set.Totals.bossesDropped()
	for name, sum := range sums {
		boss, trash := nightShares(sum.trash.weight.Sign() > 0, c)
		if dropped {
			boss, trash = integer(0), integer(1)
		}
		total, weight := integer(0), integer(0)
		for _, group := range []struct {
			g     *groupTotal
			share *big.Rat
		}{{&sum.boss, boss}, {&sum.trash, trash}} {
			if group.g.weight.Sign() > 0 {
				total = add(total, mul(group.share, div(&group.g.points, &group.g.weight)))
				weight = add(weight, group.share)
			}
		}
		if weight.Sign() > 0 {
			out.Parts[name] = div(total, weight)
		} else {
			// There is no mean to publish, but a retained measurement
			// still rules out a night-wide "not built" label.
			if out.UnweightedParts == nil {
				out.UnweightedParts = map[string]bool{}
			}
			out.UnweightedParts[name] = true
		}
	}
	if len(out.UnweightedParts) > 0 {
		out.ExcludedParts = slices.DeleteFunc(out.ExcludedParts, func(name string) bool { return out.UnweightedParts[name] })
	}
	// A part not built in one fight but measured in another shows its value.
	out.ExcludedParts = slices.DeleteFunc(out.ExcludedParts, func(name string) bool { return out.Parts[name] != nil })
	slices.Sort(out.ExcludedParts)
	out.ExcludedParts = slices.Compact(out.ExcludedParts)
	return out, nil
}
