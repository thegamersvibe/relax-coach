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
)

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
			if x.Kind == model.Damage && x.Stream != model.SwingSource && x.InfoUnit == id && x.HP == model.Some(0) {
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
