package pipeline

import (
	"math/big"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// sharePool pools the shares a player's activity was compared with, each
// weighted by the time it was judged over, and where they came from.
type sharePool struct {
	sum               *big.Rat
	weight            int64
	spec, wipes, role int64 // pulls by the public spec number, wipes among them, pulls by our role median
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
	s.spec++
	if f.Success != model.Some(1) {
		s.wipes++
	}
}

func (s *sharePool) mean() *big.Rat { return new(big.Rat).Quo(s.sum, big.NewRat(s.weight, 1)) }

// text names the pooled share and what it is. Only for a pool with a pull
// judged by the public number; by is the weight, left out when empty.
func (s *sharePool) text(by string) string {
	d := ratPct1(s.mean())
	if s.role == 0 {
		d += " for the middle player of his spec on these bosses (Warcraft Logs)"
		if s.wipes > 0 {
			d += ", wipes adjusted to our raid"
		}
		return d
	}
	if by != "" {
		d += " weighted by " + by
	}
	source := "Warcraft Logs"
	if s.wipes > 0 {
		source += ", wipes adjusted to our raid"
	}
	return d + ": the middle player of his spec on " + plural(s.spec, "pull", "pulls") + " (" + source + "), a role median of our raid on " + plural(s.role, "pull", "pulls")
}
