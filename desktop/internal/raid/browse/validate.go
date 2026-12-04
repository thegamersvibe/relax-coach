package browse

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"math"
	"strings"
	"unicode/utf8"
)

const maxSafe = math.MaxInt64 >> 10

func validText(s string) bool {
	if !utf8.ValidString(s) || s == "" {
		return false
	}
	// Zod string limits use JavaScript's UTF-16 length, not rune count.
	units := 0
	for _, r := range s {
		units++
		if r > '\uffff' {
			units++
		}
		if units > 256 {
			return false
		}
	}
	return true
}
func validateInput(in Input, doc document) error {
	if !validText(in.Engine) || in.DeathWindowMs > maxSafe {
		return fmt.Errorf("browse: invalid engine or death window")
	}
	if doc.Raid.Name != nil && !validText(*doc.Raid.Name) || doc.Raid.InstanceID != nil && (*doc.Raid.InstanceID < 0 || *doc.Raid.InstanceID > maxSafe) {
		return fmt.Errorf("browse: invalid raid metadata")
	}
	for name := range doc.Players {
		if !validText(name) {
			return fmt.Errorf("browse: invalid player name")
		}
	}
	for _, f := range doc.Fights {
		complete := f.Type == "boss" && !f.Partial
		if !fightIDPattern.MatchString(f.ID) || complete && len(f.ID) != 64 || !complete && !strings.Contains(f.ID, ":") || !validText(f.Name) || f.Start.TimeMs < doc.Start.TimeMs || f.DurationMs != nil && (*f.DurationMs < 0 || *f.DurationMs > maxSafe) || f.EncounterID != nil && (*f.EncounterID < 0 || *f.EncounterID > maxSafe) {
			return fmt.Errorf("browse: invalid fight identity or metadata")
		}
	}
	roster := map[string]string{}
	for _, p := range in.Result.Roster {
		roster[p.ID] = p.Name
	}
	for _, f := range in.Result.Fights {
		if len(f.Events) == 0 {
			return fmt.Errorf("browse: fight events not retained")
		}
		if f.StartMs < -maxSafe || f.EndMs > maxSafe || f.EndMs < f.StartMs || f.EndMs-f.StartMs > maxSafe {
			return fmt.Errorf("browse: invalid fight clock")
		}
		members := map[string]bool{}
		for _, p := range f.Players {
			if name, ok := roster[p.ID]; !ok || name != p.Name || members[p.ID] {
				return fmt.Errorf("browse: invalid fight roster")
			}
			members[p.ID] = true
		}
		for _, owner := range f.Owners {
			if !members[owner] {
				return fmt.Errorf("browse: pet owner absent from fight")
			}
		}
		// A conservative sum guard prevents integer overflow in every metric and
		// preserves exact JavaScript integers, before any aggregation or allocation.
		var total int64
		for _, e := range f.Events {
			if e.Kind != model.Damage && e.Kind != model.Heal {
				continue
			}
			if e.Stream == model.SwingSource {
				continue
			}
			if e.TimeMs < -maxSafe || e.TimeMs > maxSafe || e.SpellID < 0 || e.SpellID > maxSafe || !validText(spellName(e)) || e.Src.Name != "" && !validText(e.Src.Name) || e.Dst.Name != "" && !validText(e.Dst.Name) {
				return fmt.Errorf("browse: invalid event metadata")
			}
			if !e.Amount.Present || e.Amount.V < 0 || e.Amount.V > maxSafe-total {
				return fmt.Errorf("browse: invalid or overflowing amounts")
			}
			total += e.Amount.V
			if e.Overheal.Present {
				n := max(int64(0), e.Overheal.V)
				if n > maxSafe-total {
					return fmt.Errorf("browse: overflowing overheal")
				}
				total += n
			}
			if e.Overkill.Present && e.Overkill.V > maxSafe || e.HP.Present && e.HP.V > maxSafe || e.HPMax.Present && e.HPMax.V > maxSafe {
				return fmt.Errorf("browse: invalid optional amount")
			}
		}
	}
	return nil
}
