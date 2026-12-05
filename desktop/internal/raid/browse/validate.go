package browse

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"math"
	"strings"
	"unicode/utf8"
)

const maxSafe = math.MaxInt64 >> 10

func validateGearSnapshot(c model.Combatant) error {
	if err := validateWire("gearLimits", object{"talents": len(c.Talents), "gear": len(c.Gear), "slots": 0, "itemId": 0, "itemLevel": 0}); err != nil {
		return err
	}
	for _, g := range c.Gear {
		if err := validateRule(wireSchema["gearLimits"].Fields["itemId"], g.ItemID, "gear.itemId"); err != nil {
			return err
		}
		if err := validateRule(wireSchema["gearLimits"].Fields["itemLevel"], g.ItemLevel, "gear.itemLevel"); err != nil {
			return err
		}
	}
	return nil
}
func validateGearChangedSlots(count, firstLength int) error {
	if err := validateRule(wireSchema["gearLimits"].Fields["slots"], count, "gear.slots"); err != nil {
		return err
	}
	if count > firstLength {
		return schemaError("gear.slots", "count exceeds first recorded gear length")
	}
	return nil
}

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
	if !validText(in.Engine) {
		return fmt.Errorf("browse: invalid engine or death window")
	}
	if err := schemaNumber("deathWindowMs", in.DeathWindowMs, 1, maxSafe); err != nil {
		return err
	}
	if err := validateRule(wireSchema["signed"], doc.Start.TimeMs, "browse.start.timeMs"); err != nil {
		return err
	}
	if doc.Raid.InstanceID != nil {
		if err := schemaNumber("browse.raid.instanceId", *doc.Raid.InstanceID, 0, maxSafe); err != nil {
			return err
		}
	}
	if doc.Raid.Name != nil && !validText(*doc.Raid.Name) {
		return fmt.Errorf("browse: invalid raid metadata")
	}
	for name := range doc.Players {
		if !validText(name) {
			return fmt.Errorf("browse: invalid player name")
		}
	}
	for _, f := range doc.Fights {
		for _, field := range []struct {
			name  string
			value any
			rule  string
		}{
			{"summary.durationMs", ptr(f.DurationMs), "integer"},
			{"summary.encounterId", ptr(f.EncounterID), "integer"},
			{"summary.start.timeMs", f.Start.TimeMs, "signed"},
		} {
			if err := validateRule(wireRule{Ref: field.rule, Nullable: true}, field.value, field.name); err != nil {
				return err
			}
		}
		complete := f.Type == "boss" && !f.Partial
		if !fightIDPattern.MatchString(f.ID) || complete && len(f.ID) != 64 || !complete && !strings.Contains(f.ID, ":") || !validText(f.Name) || f.Start.TimeMs < doc.Start.TimeMs {
			return fmt.Errorf("browse: invalid fight identity or metadata")
		}
	}
	roster := map[string]string{}
	for _, p := range in.Result.Roster {
		roster[p.ID] = p.Name
	}
	for _, f := range in.Result.Fights {
		if err := schemaNumber("browse.raid.size", f.GroupSize, 0, maxSafe); err != nil {
			return err
		}
		if len(f.Events) == 0 {
			return fmt.Errorf("browse: fight events not retained")
		}
		if err := schemaNumber("fight.endMs", f.EndMs, -maxSafe, maxSafe); err != nil {
			return err
		}
		if err := schemaNumber("fight.durationMs", f.EndMs-f.StartMs, 0, maxSafe); err != nil {
			return err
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
			if err := schemaNumber("event.timeMs", e.TimeMs, -maxSafe, maxSafe); err != nil {
				return err
			}
			if e.Kind != model.Damage && e.Kind != model.Heal {
				continue
			}
			if e.Kind == model.Damage && e.Stream == model.SwingSource {
				continue
			}
			if !validText(spellName(e)) || e.Src.Name != "" && !validText(e.Src.Name) || e.Dst.Name != "" && !validText(e.Dst.Name) {
				return fmt.Errorf("browse: invalid event metadata")
			}
			if err := schemaNumber("event.spellId", e.SpellID, 0, maxSafe); err != nil {
				return err
			}
			if !e.Amount.Present {
				return schemaError("event.amount", "is missing")
			}
			if err := schemaNumber("event.amount", e.Amount.V, 0, maxSafe-total); err != nil {
				return err
			}
			total += e.Amount.V
			if e.Overheal.Present {
				n := max(int64(0), e.Overheal.V)
				if n > maxSafe-total {
					return schemaError("event.overheal", "overflows aggregate safe integer range")
				}
				total += n
			}
			for _, field := range []struct {
				name  string
				value model.Opt
			}{
				{"event.overkill", e.Overkill}, {"event.hp", e.HP}, {"event.hpMax", e.HPMax},
			} {
				if field.value.Present && field.value.V > maxSafe {
					return schemaError(field.name, "exceeds safe integer range")
				}
			}
		}
	}
	return nil
}
