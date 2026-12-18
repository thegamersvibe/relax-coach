package pipeline

import (
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Tank judging B, facts only: boss melee at a tank, pooled over exactly the
// pulls W3 pools (score.SurvivalPooled): with the tank survival switch on
// (in.MeleeCells), his counted raid boss pulls on a tank row with a melee
// cell for his profile, the avoided line over the
// avoided cells and the two hit lines over the crit+crush cells. No cell, no
// line. These lines are Why text; they never score, never feed a Next fix
// and never change a part's diagnostics. Boss melee is the W3 filter
// (score/tank_survival.go bossMelee): swings from a boss unit or an
// encounter melee unit (f.MeleeUnits), without the swings on his corpse
// (cfg.CorpseHits), counted per pull while its events exist (pullSwings).

// avoidWords are the SWING_MISSED words that are an avoided swing, in the
// order the line lists them. ABSORB (a fully absorbed swing), RESIST, IMMUNE,
// EVADE and the rest are swings that were not avoided.
var avoidWords = []string{"DODGE", "PARRY", "MISS", "BLOCK"}

type swingFacts struct {
	swings, landed  int64
	avoided         map[string]int64
	crits, crushing int64
	partlyBlocked   int64
	hitTotal        *big.Int // amount + absorbed + blocked over landed hits
}

// pullSwings counts one boss pull's boss melee per target unit while the
// pull still holds its events (AvoidTally.Add, in the streamed and the
// one-pass read alike). The Why reads only these counts, never the events: a
// streamed read drops a pull's events once it is scored. Size: one entry per
// unit a boss or melee unit swung at in the pull, each a fixed set of
// counters (at most len(avoidWords) avoided keys and one sum); no event is
// kept.
func pullSwings(f model.Fight) map[string]*swingFacts {
	out := map[string]*swingFacts{}
	at := func(id string) *swingFacts {
		if out[id] == nil {
			out[id] = &swingFacts{avoided: map[string]int64{}, hitTotal: new(big.Int)}
		}
		return out[id]
	}
	corpse := cfg.CorpseHits(f.Events)
	copies := model.AbsorbedSwingCopies(f.Events, corpse)
	for i, e := range f.Events {
		if copies[i] {
			continue
		}
		if corpse[i] || !slices.Contains(f.BossUnits, e.Src.ID) && !slices.Contains(f.MeleeUnits, e.Src.ID) {
			continue
		}
		switch {
		case e.Kind == model.Missed && e.Sub == model.SubSwingMissed:
			sf := at(e.Dst.ID)
			sf.swings++
			if slices.Contains(avoidWords, e.MissType) {
				sf.avoided[e.MissType]++
			}
		case e.Kind == model.Damage && e.Stream == model.SwingLanded:
			sf := at(e.Dst.ID)
			sf.swings++
			sf.landed++
			if e.Crit {
				sf.crits++
			}
			if e.Crushing {
				sf.crushing++
			}
			if e.Blocked > 0 {
				sf.partlyBlocked++
			}
			sf.hitTotal.Add(sf.hitTotal, big.NewInt(nonneg(e.Amount)))
			sf.hitTotal.Add(sf.hitTotal, big.NewInt(nonneg(e.Absorbed)))
			sf.hitTotal.Add(sf.hitTotal, big.NewInt(int64(e.Blocked)))
		}
	}
	return out
}

// gatherSwings pools the stored per-pull counts (in.Swings) over the pulls
// W3 pools, per measure. It never reads a pull's events.
func gatherSwings(in ExplainInput) swingFacts {
	sf := swingFacts{avoided: map[string]int64{}, hitTotal: new(big.Int)}
	// The counted pulls are the night role's; a tank row among them is the
	// tank's pull.
	counted, _ := countedFights(in)
	id := in.Night.PlayerID
	for _, fs := range in.Night.Fights {
		f, ok := in.Fights[fs.FightID]
		if !ok || counted[fs.FightID] == nil {
			continue
		}
		swings := score.SurvivalPooled(in.MeleeCells, in.Config, in.RunKind, f, id, fs.Role, cfg.MeleeMetricAvoided)
		hits := score.SurvivalPooled(in.MeleeCells, in.Config, in.RunKind, f, id, fs.Role, cfg.MeleeMetricCritCrush)
		p := in.Swings[fs.FightID][id]
		if p == nil {
			continue
		}
		if swings {
			sf.swings += p.swings
			for w, n := range p.avoided {
				sf.avoided[w] += n
			}
		}
		if hits {
			sf.landed += p.landed
			sf.crits += p.crits
			sf.crushing += p.crushing
			sf.partlyBlocked += p.partlyBlocked
			sf.hitTotal.Add(sf.hitTotal, p.hitTotal)
		}
	}
	return sf
}

// tankSwingLines renders the facts; no pooled boss swing, no avoided line,
// and no pooled landed hit, no hit lines.
func tankSwingLines(in ExplainInput) []string {
	sf := gatherSwings(in)
	var lines []string
	if sf.swings > 0 {
		lines = append(lines, avoidedLine(sf))
	}
	if sf.landed == 0 {
		return lines
	}
	hits := strconv.FormatInt(sf.landed, 10)
	lines = append(lines, plural(sf.crits, "crit", "crits")+" and "+plural(sf.crushing, "crushing blow", "crushing blows")+" from "+hits+" boss hits")
	avg := new(big.Rat).SetFrac(sf.hitTotal, big.NewInt(sf.landed))
	line := "Boss hits averaged " + avg.FloatString(0) + " damage before absorbs and blocks"
	if sf.partlyBlocked > 0 {
		line += "; " + strconv.FormatInt(sf.partlyBlocked, 10) + " of " + hits + " partly blocked"
	}
	return append(lines, line)
}

func avoidedLine(sf swingFacts) string {
	var avoided int64
	var split []string
	for _, w := range avoidWords {
		if n := sf.avoided[w]; n > 0 {
			avoided += n
			split = append(split, strings.ToLower(w)+" "+strconv.FormatInt(n, 10))
		}
	}
	line := "Avoided " + strconv.FormatInt(avoided, 10) + " of " + strconv.FormatInt(sf.swings, 10) + " boss swings (" + ratPct1(big.NewRat(avoided, sf.swings)) + ")"
	if len(split) > 0 {
		line += ": " + strings.Join(split, ", ")
	}
	return line
}
