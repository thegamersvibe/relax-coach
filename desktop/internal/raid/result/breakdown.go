package result

import (
	"fmt"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// BreakdownReady is off until the strict site reader accepts the sibling
// key and its new canonical decimal paths.
const BreakdownReady = false

// Breakdown has no free-form labels. Totals come from the night score,
// never from adding a second set of per-part comparisons.
type Breakdown struct {
	Role  string
	Parts []BreakdownPart
}

type BreakdownPart struct {
	Part, State string
	Weight      int64 // hundredths of one percentage point
	Tenths      model.Opt
	Coverage    int // hundredths
}

// maxWeightHundredths is a whole night's weight, 100%, in hundredths of a percentage point.
const (
	hundredthsPerPercent = 100
	maxWeightHundredths  = 100 * hundredthsPerPercent
)

func BreakdownParts() []string {
	return []string{"output", "activity", "mechanics", "utility", "preparation", "mana"}
}
func BreakdownRoles() []string { return []string{"dps", "healer", "tank"} }
func BreakdownStates() []string {
	return []string{"measured", "notBuilt", "excluded", "notMeasured", "notCounted"}
}

func (b Breakdown) validate() error {
	if b.Role == "" && len(b.Parts) == 0 {
		return nil
	} // no scored role or role split
	keys := BreakdownParts()
	if !slices.Contains(BreakdownRoles(), b.Role) || len(b.Parts) < len(keys)-1 || len(b.Parts) > len(keys) || len(b.Parts) == len(keys) && b.Role != "healer" {
		return fmt.Errorf("result: invalid breakdown role or row count")
	}
	for i, p := range b.Parts {
		if keys[i] != p.Part || !slices.Contains(BreakdownStates(), p.State) || p.Weight < 0 || p.Weight > maxWeightHundredths {
			return fmt.Errorf("result: invalid breakdown row")
		}
		if (p.State == "measured") != p.Tenths.Present || p.Tenths.Present != (p.Coverage > 0) || validateTotal(p.Tenths, p.Coverage) != nil {
			return fmt.Errorf("result: inconsistent breakdown measurement")
		}
		if p.State == "notCounted" && p.Part != "utility" {
			return fmt.Errorf("result: not an add-only part")
		}
	}
	return nil
}

func (b Breakdown) object(n model.NightScore) object {
	rows := make([]any, 0, len(b.Parts))
	for _, p := range b.Parts {
		rows = append(rows, object{"part": p.Part, "state": p.State, "weight": decimal{p.Weight, 100}, "points": points(p.Tenths), "possible": 100, "coverage": decimal{int64(p.Coverage), 100}})
	}
	return object{"role": text(b.Role), "score": points(n.Tenths), "coverage": decimal{int64(n.Coverage), 100}, "parts": rows}
}
