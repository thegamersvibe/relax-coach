package score

import (
	"math/big"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Score judges the fights of ONE run, never a mixture of instances. It returns
// players in ID order; Rank is a separate competition rank among normal scores.
// The caller owns configVersion and lists unmatched reports through MatchPrep.
// Unknown runs and index-only fights are not judged; dungeon scores have no rank.
func Score(fights []model.Fight, deaths []model.Death, reports []model.PrepReport, c cfg.Config) []model.NightScore {
	n := NewNight(fights, reports, c)
	for _, f := range fights {
		n.Fight(f, deaths)
	}
	return n.Result()
}

// Night scores one run a fight at a time, so a caller can drop each fight's
// events once it is judged. NewNight needs only the run's fight metadata
// (players and admission); Fight must then see every fight with its events,
// in run order; Result equals Score over the same fights.
type Night struct {
	c       cfg.Config
	kind    model.RunKind
	matched map[string][]model.PrepReport
	ids     []string
	index   map[string]int
	out     []model.NightScore
	sums    []nightTotals
}

func NewNight(fights []model.Fight, reports []model.PrepReport, c cfg.Config) *Night {
	c = c.Snapshot()
	names := []string{}
	players := map[string]model.Actor{}
	bossPlayers := map[string]bool{}
	kind := model.RunUnknown
	admittedBoss := false
	for _, f := range fights {
		k, _ := f.AdmissionKind(c.InstanceKind)
		if k != model.RunUnknown {
			kind = k
			admittedBoss = admittedBoss || f.Boss
		}
		for _, p := range f.Players {
			names = append(names, p.Name)
			players[p.ID] = p
			if f.Boss {
				bossPlayers[p.ID] = true
			}
		}
	}
	if kind == model.RunRaid && !admittedBoss {
		kind = model.RunUnknown
	}
	matched, _ := MatchPrep(reports, names)
	ids := []string{}
	for id := range players {
		if kind != model.RunRaid || bossPlayers[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	n := &Night{c: c, kind: kind, matched: matched, ids: ids, index: map[string]int{}, out: make([]model.NightScore, len(ids)), sums: make([]nightTotals, len(ids))}
	for i, id := range ids {
		n.index[id] = i
		n.out[i].PlayerID = id
	}
	return n
}

// Fight judges one fight. Deaths may be the run's or just this fight's: only
// deaths with this fight's ID count.
func (n *Night) Fight(f model.Fight, deaths []model.Death) {
	c, matched, index, out, sums := n.c, n.matched, n.index, n.out, n.sums
	// The run's label controls ranking, not another fight's admission.
	fightKind, _ := f.AdmissionKind(c.InstanceKind)
	if len(f.Events) == 0 || fightKind == model.RunUnknown {
		return
	}
	all := views(f, c)
	for _, id := range n.ids {
		v := all[id]
		if v == nil || (v.role != "tank" && v.role != "healer" && v.role != "dps") {
			continue
		}
		fs := model.FightScore{FightID: f.ID, PlayerID: id, Role: v.role}
		coverage := integer(0)
		d := duration(f)
		if d.Present && d.V < c.Scoring.Confidence.LowConfidenceFightMs {
			fs.Flags = append(fs.Flags, "lowConfidenceFight")
		}
		if f.Partial {
			fs.Flags = append(fs.Flags, "partialFight")
		}
		specBaselineApplied := false
		if !f.Partial && d.Present && d.V > 0 && v.observed {
			parts := []partResult{output(f, v, all, deaths, c), activity(v, all, c), mechanics(f, v, deaths, c), utility(f, v, c), preparation(f, matched[v.actor.Name], c)}
			fs.Tenths, fs.Coverage, coverage = combine(parts, partWeights(v.role, c), c)
			for _, p := range parts {
				specBaselineApplied = specBaselineApplied || p.specBaselineApplied
				fs.Parts = append(fs.Parts, p.Part)
			}
		} else {
			for _, name := range []string{"output", "activity", "mechanics", "utility", "preparation"} {
				fs.Parts = append(fs.Parts, model.Part{Name: name})
			}
		}
		if !specBaselineApplied {
			fs.Flags = append(fs.Flags, "uncalibratedSpec")
		}
		i := index[id]
		out[i].Fights = append(out[i].Fights, fs)
		sums[i].include(f, fs, coverage, c)
		for _, p := range fs.Parts {
			if p.Tenths.Present && p.Baseline != "" {
				out[i].Baseline = p.Baseline
			}
		}
	}
}

func (n *Night) Result() []model.NightScore {
	out := n.out
	coverage := make([]*big.Rat, len(out))
	for i := range out {
		out[i].Tenths, out[i].Coverage, coverage[i] = n.sums[i].result(n.c)
	}
	if n.kind == model.RunRaid {
		rank(out, coverage, n.c)
	}
	// Invalid generated metadata is a programming error, never publishable output.
	if err := Validate(out); err != nil {
		panic(err)
	}
	return out
}
