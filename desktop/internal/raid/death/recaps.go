package death

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

// Recap is the existing death view's last-ten-event selection, not a verdict.
// Rows remain in log order; equal-time deaths retain their event identity.
type Recap struct {
	PlayerID string
	TimeMs   int64
	Events   []model.Event
}

// Recaps shares Review's life-bounded window and recap selector without running
// any classifier. windowMs is cfg.Scoring.Death.WindowMs from the scored snapshot.
// Absorb events remain in this engine selection; consumers whose format cannot
// represent them must not mislabel them as healing or damage.
func Recaps(f model.Fight, windowMs int64) []Recap {
	if windowMs <= 0 {
		return nil
	}
	v := newView(f)
	var out []Recap
	for i, e := range v.events {
		if !e.IsDeath() {
			continue
		}
		if _, ok := v.players[e.Dst.ID]; !ok {
			continue
		}
		i, ok := v.died(i)
		if !ok {
			continue
		}
		e = v.events[i]
		_, window := v.deathWindow(e.Dst.ID, e.TimeMs-windowMs, i)
		out = append(out, Recap{PlayerID: e.Dst.ID, TimeMs: e.TimeMs, Events: recapEvents(window, e.Dst.ID)})
	}
	return out
}
