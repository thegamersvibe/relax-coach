package cfg

import (
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A priest who dies stays up as the Spirit of Redemption for 15 s, and the log
// writes his UNIT_DIED only when the spirit ends. The spirit itself is never
// named, but the killing hit shows him at 0 health.
const (
	spiritMinMs = int64((14*time.Second + 500*time.Millisecond) / time.Millisecond)
	spiritMaxMs = int64((15*time.Second + 500*time.Millisecond) / time.Millisecond)
	// spiritLineMs: a death line sooner than this after the killing hit is an
	// ordinary one and stands where it is.
	spiritLineMs = int64(time.Second / time.Millisecond)
)

// killingHit reports a hit that shows its target at 0 health. A sample with no
// maximum (0/0) says nothing about his health.
func killingHit(e model.Event) bool {
	return e.Kind == model.Damage && e.Stream != model.SwingSource && e.InfoUnit == e.Dst.ID && e.HP == model.Some(0) && e.HPMax.Present && e.HPMax.V > 0
}

// PriestDeaths reads priests' deaths from the killing hit (scoring 1.14.0).
// late is SpiritDeaths plus every death line spiritLineMs to spiritMaxMs after
// the killing hit: a spirit can end early. open holds the killing hits with no
// death line at all, because he was revived first or the pull ended: such a
// hit is the death itself. The wipe call keeps the death lines (WipeCall).
func PriestDeaths(f model.Fight) (late map[int]int, open map[int]bool) {
	late, open = SpiritDeaths(f), map[int]bool{}
	if !Monotonic(f.Events) {
		return late, open
	}
	if late == nil {
		late = map[int]int{}
	}
	hit := map[string]int{} // priest -> his killing hit, not closed yet
	for i, e := range f.Events {
		id := e.Dst.ID
		if f.Classes[id] != "PRIEST" && !strings.HasPrefix(f.Specs[id], "PRIEST.") {
			continue
		}
		j, dying := hit[id]
		if dying && e.TimeMs-f.Events[j].TimeMs > spiritMaxMs {
			delete(hit, id)
			dying = false
		}
		switch {
		case e.Kind == model.Resurrect:
			if dying {
				open[j] = true
			}
			delete(hit, id)
		case e.IsDeath():
			if _, known := late[i]; dying && !known && e.TimeMs-f.Events[j].TimeMs >= spiritLineMs {
				late[i] = j
			}
			delete(hit, id)
		case killingHit(e):
			hit[id] = i
		}
	}
	for _, j := range hit {
		if f.Events[len(f.Events)-1].TimeMs-f.Events[j].TimeMs <= spiritMaxMs {
			open[j] = true
		}
	}
	return late, open
}

// SpiritDeaths maps the index of a priest's death line that only ends his
// spirit to the index of the hit that killed him: the last damage on him at 0
// health, spiritMinMs to spiritMaxMs before the line, with no resurrection in
// between. The value is -1 when that hit already had its own death line: the
// same death, logged twice. Every other death is absent and stands at its line.
// Health above 0 or a hit in between is no new life: the spirit has both.
// Events are in log order; with a backward clock step nothing is mapped.
func SpiritDeaths(f model.Fight) map[int]int {
	if !Monotonic(f.Events) {
		return nil
	}
	var out map[int]int
	for i, e := range f.Events {
		id := e.Dst.ID
		if !e.IsDeath() || f.Classes[id] != "PRIEST" && !strings.HasPrefix(f.Specs[id], "PRIEST.") {
			continue
		}
		hit, line := -1, false
		for j := i - 1; j >= 0 && e.TimeMs-f.Events[j].TimeMs <= spiritMaxMs; j-- {
			x := f.Events[j]
			if x.Dst.ID != id {
				continue
			}
			early := e.TimeMs-x.TimeMs >= spiritMinMs
			if x.Kind == model.Resurrect || x.IsDeath() && !early {
				break // another life
			}
			if x.IsDeath() {
				line = true
				continue
			}
			if killingHit(x) {
				if early {
					hit = j
				}
				break // the last hit at 0 health decides
			}
		}
		if hit < 0 {
			continue
		}
		if line {
			hit = -1
		}
		if out == nil {
			out = map[int]int{}
		}
		out[i] = hit
	}
	return out
}
