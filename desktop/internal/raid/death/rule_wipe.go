package death

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func init() { Register(1, afterWipe) }
func afterWipe(c *context) verdict {
	if c.wipeCall.Present && c.at > c.wipeCall.V {
		// Keep priority, but still count other actual matches for confidence.
		return verdict{cause: AfterWipeCall, owner: model.OwnerNobody}
	}
	return verdict{}
}

// With a monotonic clock (classify declines any step), a call on a later line
// is never strictly earlier than this death, so time order equals log order.
// cfg.WipeCall is shared with the score's avoidable measure.
func wipeCall(v *fightView, p cfg.Death) model.Opt {
	return cfg.WipeCall(v.f, p)
}
func summaries(v *fightView, deaths []model.Death, p cfg.Death) []model.Wipe {
	if !v.f.Boss || v.f.Success != model.Some(0) || p.SummaryWindowMs == nil {
		return nil
	}
	end := v.f.EndMs
	for _, e := range v.events {
		if e.Kind == model.EncounterEnd {
			end = e.TimeMs
			break
		}
	}
	w := model.Wipe{FightID: v.f.ID, FirstDeath: -1}
	// Keep the observed wipe, but never name an order from a stepped clock.
	if v.clock && len(deaths) > 0 && deaths[0].TimeMs <= end {
		w.FirstDeath = 0
		for i := 1; i < len(deaths); i++ {
			if deaths[i].TimeMs-deaths[0].TimeMs > *p.SummaryWindowMs {
				break
			}
			w.Following = append(w.Following, i)
		}
	}
	return []model.Wipe{w}
}
