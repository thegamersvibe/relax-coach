package pipeline

import (
	"math/big"
	"strconv"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// sharePool pools the shares a player's activity was compared with, each
// weighted by the time it was judged over, and where they came from.
type sharePool struct {
	sum    *big.Rat
	weight int64
	// Pulls by the public number of his spec on that boss, by his spec over
	// all bosses, the wipes among both, and by our own role median.
	boss, pooled, wipes, role int64
}

func (s *sharePool) add(share *big.Rat, ms int64, c map[string]int64, f model.Fight) {
	if s.sum == nil {
		s.sum = new(big.Rat)
	}
	s.sum.Add(s.sum, new(big.Rat).Mul(share, big.NewRat(ms, 1)))
	s.weight += ms
	if c[score.SpecActiveEntries] == 0 {
		s.role++
		return
	}
	if c[score.SpecActivePooled] == 1 {
		s.pooled++
	} else {
		s.boss++
	}
	if f.Success != model.Some(1) {
		s.wipes++
	}
}

func (s *sharePool) mean() *big.Rat { return new(big.Rat).Quo(s.sum, big.NewRat(s.weight, 1)) }

// kinds is how many different comparisons the pool holds.
func (s *sharePool) kinds() int {
	n := 0
	for _, pulls := range []int64{s.boss, s.pooled, s.role} {
		if pulls > 0 {
			n++
		}
	}
	return n
}

// Who a player was compared with, as his card names it.
const (
	againstSpec   = "public players of your spec"
	againstPooled = "over all bosses"
	againstRaid   = "our own raid"
	levelTakenOut = "the pull's own level taken out"
)

// text names the pooled share and whose it is, with the pulls behind each
// comparison when there is more than one.
func (s *sharePool) text() string {
	var from []string
	add := func(pulls int64, name string) {
		if pulls == 0 {
			return
		}
		if s.kinds() > 1 && len(from) == 0 {
			name += " (" + plural(pulls, "pull", "pulls") + ")"
		} else if s.kinds() > 1 {
			name += " (" + strconv.FormatInt(pulls, 10) + ")" // short: the line has a limit
		}
		from = append(from, name)
	}
	add(s.boss, againstSpec+" on the boss")
	if s.boss > 0 {
		add(s.pooled, againstPooled)
	} else {
		add(s.pooled, againstSpec+" "+againstPooled)
	}
	add(s.role, againstRaid)
	d := ratPct1(s.mean()) + " for " + strings.Join(from, ", ")
	if s.wipes > 0 {
		level := levelTakenOut
		if len(from) == 3 {
			level = strings.TrimPrefix(level, "the pull's ") // the longest text passes the line limit
		}
		d += "; wipes: " + level
	}
	return d
}

// comparedWith is the sentence naming what one pull's part was compared with,
// "" for a part that is no comparison with other players.
func comparedWith(p model.Part, f model.Fight) string {
	c := p.Evidence.Counts
	who := ""
	switch {
	case strings.HasPrefix(p.Baseline, "external:"):
		who = againstSpec + " on this boss"
	case p.Name == "activity" && c[score.SpecActiveEntries] > 0:
		who = againstSpec + " on this boss"
		if c[score.SpecActivePooled] == 1 {
			who = againstSpec + " " + againstPooled
		}
		if f.Success != model.Some(1) {
			who += ", with " + levelTakenOut
		}
	case p.Name == "activity" && c["baseline_active_num"] > 0, p.Name == "output" && c["baseline_damage_num"] > 0:
		who = againstRaid
	default:
		return ""
	}
	return " Against " + who + "."
}
