package browse

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"math"
	"strings"
	"unicode/utf8"
)

const maxSafe = math.MaxInt64 >> 10

// validatePositionCounts checks the retained output against the site's projection.
func validatePositionCounts(pets, bosses, enemies, deaths, steps, points int) error {
	return validateWire("positionsLimits", object{"pets": pets, "bosses": bosses, "enemies": enemies, "deaths": deaths, "steps": steps, "points": points})
}

// Count the actual output, including derived coverage, before publishing it.
func validateAuraCounts(spells, players, enemies, consumables, raidBuffs []any) error {
	playerAuras, enemyAuras, auraIntervals, totalAuras, totalIntervals, missing := 0, 0, 0, 0, 0, 0
	for _, row := range players {
		count := len(row.(object)["auras"].([]any))
		if count > len(spells) {
			return schemaError("auras.playerAuras", "exceeds spell table length")
		}
		playerAuras = max(playerAuras, count)
	}
	for _, row := range enemies {
		enemyAuras = max(enemyAuras, len(row.(object)["auras"].([]any)))
	}
	// Count final stored pairs after union and clipping. Legacy null detail
	// contributes no rendered bars.
	for _, group := range [][]any{players, enemies} {
		for _, row := range group {
			totalAuras += len(row.(object)["auras"].([]any))
			for _, aura := range row.(object)["auras"].([]any) {
				if intervals, ok := aura.(object)["intervals"].([]any); ok {
					auraIntervals = max(auraIntervals, len(intervals)/2)
					totalIntervals += len(intervals) / 2
				}
			}
		}
	}
	for _, row := range raidBuffs {
		missing = max(missing, len(row.(object)["missing"].([]any)))
	}
	return validateWire("aurasLimits", object{"spells": len(spells), "players": len(players), "enemies": len(enemies),
		"playerAuras": playerAuras, "enemyAuras": enemyAuras, "auraIntervals": auraIntervals, "totalAuras": totalAuras, "totalIntervals": totalIntervals, "consumables": len(consumables), "raidBuffs": len(raidBuffs), "missing": missing})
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
			// A run player who owns a pet here must be a participant of this
			// fight. Only an owner outside the run roster (an outsider removed by
			// night membership) may be absent, and it must still be a player.
			if _, known := roster[owner]; known && !members[owner] {
				return fmt.Errorf("browse: pet owner absent from fight")
			}
			if !strings.HasPrefix(owner, "Player-") {
				return fmt.Errorf("browse: pet owner is not a player")
			}
		}
		// A conservative sum guard prevents integer overflow in every metric and
		// preserves exact JavaScript integers, before any aggregation or allocation.
		var total int64
		for _, e := range f.Events {
			if err := schemaNumber("event.timeMs", e.TimeMs, -maxSafe, maxSafe); err != nil {
				return err
			}
			if e.Kind == model.Absorb && in.IncludeAbsorbs && in.FormatVersion != 1 {
				// Gated absorbs feed per-caster and unattributed sums, so they
				// share the guard, clamped to zero exactly as they are credited.
				// A line without a logged amount is skipped and adds nothing.
				n := int64(0)
				if e.Amount.Present {
					n = max(int64(0), e.Amount.V)
				}
				if err := schemaNumber("event.amount", n, 0, maxSafe-total); err != nil {
					return err
				}
				total += n
				continue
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
