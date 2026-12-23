package fights

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

// FirstPull is the start of the night's first complete boss pull, on the log's
// local clock, and that pull's UTC offset. These are the pulls that name the
// night (result.NightID), so every log of one night has the same first pull,
// whatever each logger recorded before it. A run without one (no night file)
// gives its own start.
func (r Run) FirstPull() (startMs int64, offsetH int8) {
	startMs, offsetH = r.StartMs, r.OffsetH
	seen := false
	for i, f := range r.Fights {
		if !f.Boss || f.Partial || r.Kind == model.RunRaid && len(f.Players) == 0 || seen && f.StartMs >= startMs {
			continue
		}
		seen, startMs, offsetH = true, f.StartMs, r.OffsetH
		if i < len(r.Details) {
			offsetH = r.Details[i].OffsetH
		}
	}
	return startMs, offsetH
}
