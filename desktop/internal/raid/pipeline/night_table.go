package pipeline

import (
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// NightPartView is one row of a player's night-by-part table.
type NightPartView struct{ Name, Weight, Score string }

// NightRoleParts owns all arithmetic and role selection. Its empty-role/Split
// states carry the reason; this is display wording only, not another scorer.
func NightParts(summary score.NightSummary, c cfg.Config) ([]NightPartView, string) {
	if summary.Role == "" {
		if summary.Split {
			return nil, "role split evenly, no part comparison"
		}
		return nil, "no scored fights, no part comparison"
	}
	w := c.Scoring.Weights.DPS
	if summary.Role == "tank" {
		w = c.Scoring.Weights.Tank
	} else if summary.Role == "healer" {
		w = c.Scoring.Weights.Healer
	}
	rows := []NightPartView{}
	for _, part := range []struct {
		name   string
		weight float64
	}{
		{"output", w.Output}, {"activity", w.Activity}, {"mechanics", w.Mechanics}, {"utility", w.Utility}, {"preparation", w.Preparation}, {"mana", w.Mana},
	} {
		if part.name == "mana" && (part.weight <= 0 || score.ManaAllOff(c)) {
			continue // healer rows only (scoring 1.10.5 section 13)
		}
		value := "not measured"
		if points := summary.Parts[part.name]; points != nil {
			value = Decimal(points)
		} else if summary.UnweightedParts[part.name] {
			value = "not counted"
		}
		weight := strconv.FormatFloat(part.weight, 'f', -1, 64) + "%"
		if slices.Contains(summary.ExcludedParts, part.name) {
			// D14b's state words, never the internal "not built" (COMPILED D30b).
			value, weight = "not measured", "excluded"
			if part.name == "utility" {
				value = excludedUtilityLabel(summary, c)
			}
		}
		rows = append(rows, NightPartView{Name: strings.ToUpper(part.name[:1]) + part.name[1:], Weight: weight, Score: value})
	}
	return rows, ""
}

// A configured add-only part can be absent for the entire night without
// being unimplemented. Only claim a rejection when a counted row says so.
func excludedUtilityLabel(summary score.NightSummary, c cfg.Config) string {
	if summary.UtilityRejected {
		return "not counted"
	}
	h := c.Scoring.Healer
	if summary.Role != "healer" || len(h.UtilityWeights) == 0 {
		return "not measured" // no data for this role (COMPILED D30b)
	}
	for signal, weight := range h.UtilityWeights {
		if weight > 0 && !slices.Contains(h.UtilityOff, signal) {
			return "not measured"
		}
	}
	return "off"
}

// Decimal formats a measured value to one decimal place for display.
func Decimal(v *big.Rat) string {
	if v == nil {
		return "not measured"
	}
	text := v.FloatString(1)
	// Preserve the sign and the fact of a measurement below display precision.
	if text == "-0.0" {
		return ">-0.1"
	}
	if text == "0.0" && v.Sign() > 0 {
		return "<0.1"
	}
	return text
}
