package death

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Account says where the death lines the run's pulls read went. Every line is
// in exactly one count, and so is a priest's death that has no line (his
// killing hit). Lines no pull read are the run's (fights.Run.LostDeaths,
// fights.Result.PlayerDeaths*).
type Account struct {
	Published  int // a death of its own, listed by Review
	SpiritEnds int // ends a priest's spirit whose death is counted already
	AfterEnd   int // stamped after the run's end: Review leaves it out
	Unproven   int // a second death with no sign of life since the first
}

// Add counts one pull's deaths as Review reads them.
func (a *Account) Add(f model.Fight, runEndMs int64) {
	v := newView(f)
	for i, e := range v.events {
		if _, ok := v.players[e.Dst.ID]; !ok {
			continue
		}
		at, ok := v.died(i)
		switch {
		case !ok && e.IsDeath():
			a.SpiritEnds++
		case !ok: // no death
		case v.events[at].TimeMs > runEndMs:
			a.AfterEnd++
		case cfg.Unproven(f, e):
			a.Unproven++
		default:
			a.Published++
		}
	}
}

// Settled reports whether the run's deaths add up; lost is the run's
// fights.Run.LostDeaths. A night that isn't settled could miss a death or count
// one twice, so nobody publishes it.
func (a Account) Settled(lost int) bool { return a.AfterEnd+a.Unproven+lost == 0 }
