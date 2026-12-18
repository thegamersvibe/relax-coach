package result

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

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

func BreakdownParts() []string {
	return []string{"output", "activity", "mechanics", "utility", "preparation", "mana"}
}
func BreakdownRoles() []string { return []string{"dps", "healer", "tank"} }
func BreakdownStates() []string {
	return []string{"measured", "notBuilt", "excluded", "notMeasured", "notCounted"}
}
