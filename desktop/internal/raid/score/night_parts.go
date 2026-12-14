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
	out.Role, out.Split = electNightRole(night.Fights, func(id string) bool { return byID[id].Boss })
	if out.Role == "" {
		return out, nil
	}
	// The table reads the same fights as the score: a fight lacking a core
	// part is left out unless no fight of the role measured that part.
	farm := FarmWipes(runKind, fights, c)
	var role nightTotals
	for _, fs := range night.Fights {
		if fs.Role == out.Role {
			role.include(byID[fs.FightID], fs, integer(0), farm[fs.FightID], runKind, c)
		}
	}
	coreless := role.rankReason(out.Role, c) != ""
	// Farm wipes scale by the same cap factor as the score's fights.
	scale := farmScale(&role.boss.weight, &role.farm.weight, c)
	if coreless {
		scale = farmScale(&role.allBoss.weight, &role.allFarm.weight, c)
	}
	sums := map[string]*nightTotals{}
	for _, fs := range night.Fights {
		if fs.Role != out.Role {
			continue
		}
		out.ExcludedParts = append(out.ExcludedParts, fs.ExcludedParts()...)
		if fs.UnrankedReason != "" && !coreless {
			continue
		}
		f := byID[fs.FightID]
		w := fightWeight(f, fs, farm[f.ID], runKind, c)
		if farm[f.ID] {
			w = mul(w, scale)
		}
		for _, p := range fs.Parts {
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
	dropped := !coreless && role.bossesDropped()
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
		}
	}
	// A part not built in one fight but measured in another shows its value.
	out.ExcludedParts = slices.DeleteFunc(out.ExcludedParts, func(name string) bool { return out.Parts[name] != nil })
	slices.Sort(out.ExcludedParts)
	out.ExcludedParts = slices.Compact(out.ExcludedParts)
	return out, nil
}
