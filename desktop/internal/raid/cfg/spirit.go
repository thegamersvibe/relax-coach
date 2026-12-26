package cfg

import (
	"slices"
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
// A hit on a priest who is already dead is no death: he is dead from his death
// line to his revival, or to a line that shows him alive when he can no longer
// be the spirit (the log may omit a resurrection): at once after a line in late,
// which ended the spirit, else after spiritMaxMs. The limit runs to the end of
// the pull: a line stored after it takes no death away.
func PriestDeaths(f model.Fight) (late map[int]int, open map[int]bool) {
	late, open = SpiritDeaths(f), map[int]bool{}
	if !Monotonic(f.Events) {
		return late, open
	}
	if late == nil {
		late = map[int]int{}
	}
	end, corpse := pullEnd(f), Corpses(f.Events)
	hit := map[string]int{}    // priest -> his killing hit, not closed yet
	died := map[string]int64{} // priest -> his last death line, until a line proves a new life
	for i, e := range f.Events {
		if at, dead := died[e.InfoUnit]; dead && e.HP.Present && e.HP.V > 0 && e.TimeMs-at > spiritMaxMs {
			delete(died, e.InfoUnit)
		}
		id := e.Dst.ID
		if f.Classes[id] != "PRIEST" && !strings.HasPrefix(f.Specs[id], "PRIEST.") {
			continue
		}
		j, dying := hit[id]
		if dying && min(e.TimeMs, end)-f.Events[j].TimeMs > spiritMaxMs {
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
			died[id] = e.TimeMs
			if _, ended := late[i]; ended {
				died[id] -= spiritMaxMs // the spirit is over: health after this line is a new life
			}
		case killingHit(e):
			_, body := corpse[i]
			if _, dead := died[id]; !(body && dead) {
				hit[id] = i
			}
		}
	}
	for _, j := range hit {
		if end-f.Events[j].TimeMs <= spiritMaxMs {
			open[j] = true
		}
	}
	return late, open
}

// pullEnd is the end of the pull on the clock the score uses. The last line
// stands in when the fight has none.
func pullEnd(f model.Fight) int64 {
	switch {
	case f.Boss && f.DurationMs.Present:
		return f.StartMs + max(int64(0), f.DurationMs.V)
	case !f.Boss && f.EndMs > 0:
		return f.EndMs
	case len(f.Events) > 0:
		return f.Events[len(f.Events)-1].TimeMs
	}
	return f.StartMs
}

// SpiritHealth holds the lines whose health sample of priest id may be his
// spirit's: from his death (PriestDeaths) to the line that ends the spirit,
// his revival, or spiritMaxMs. It also covers a spirit no other line betrays,
// after a death line written at once.
func SpiritHealth(f model.Fight, id string) map[int]bool {
	out := map[int]bool{}
	if f.Classes[id] != "PRIEST" && !strings.HasPrefix(f.Specs[id], "PRIEST.") || !Monotonic(f.Events) {
		return out
	}
	late, starts := PriestDeaths(f)
	for _, hit := range late {
		if hit >= 0 {
			starts[hit] = true
		}
	}
	revive, since := Revivals(f.Events), -1
	for i, e := range f.Events {
		if slices.Contains(revive[i], id) {
			since = -1
		}
		if since >= 0 && e.InfoUnit == id && e.TimeMs-f.Events[since].TimeMs <= spiritMaxMs {
			out[i] = true
		}
		if e.Dst.ID != id {
			continue
		}
		if _, ends := late[i]; ends {
			since = -1
		} else if starts[i] || e.IsDeath() {
			since = i
		}
	}
	return out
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
