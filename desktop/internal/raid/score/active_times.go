package score

import (
	"errors"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// ActiveTimes measures every participant using the activity measure's completed
// casts, GCDs and melee intervals, unioned and clipped to time alive. Roles,
// peers, score availability and partial-fight scoring gates do not affect facts.
// An unknown boss duration or reversed pull clock is unknown, not measured zero.
// Missing configured timing refuses the measurement instead of guessing defaults.
func ActiveTimes(f model.Fight, c cfg.Config) (map[string]model.Opt, error) {
	c = c.Snapshot()
	if c.Scoring.GCDMs == nil || c.Scoring.GCDEnergyMs == nil ||
		*c.Scoring.GCDMs <= 0 || *c.Scoring.GCDEnergyMs <= 0 || c.Scoring.ActivityCastCapMs <= 0 {
		return nil, errors.New("activity timing configuration is unavailable")
	}
	out := make(map[string]model.Opt, len(f.Players))
	for _, p := range f.Players {
		out[p.ID] = model.Opt{}
	}
	d := duration(f)
	if !d.Present || d.V < 0 || (!f.Boss && f.EndMs < f.StartMs) {
		return out, nil
	}
	for id, v := range views(f, c) {
		out[id] = model.Some(v.activeMs)
	}
	return out, nil
}
