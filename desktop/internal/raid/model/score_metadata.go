package model

import "slices"

// ExcludedParts lists only parts explicitly marked not built by the scorer.
// An absent part/score is not evidence of missing configuration.
func (f FightScore) ExcludedParts() []string {
	out := []string{}
	for _, p := range f.Parts {
		if p.NotBuilt {
			out = append(out, p.Name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (n NightScore) ExcludedParts() []string {
	out := []string{}
	for _, f := range n.Fights {
		out = append(out, f.ExcludedParts()...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Unranked reasons are a closed, name-free list. The scorer emits only these
// values, and an opted-in writer refuses anything else before publication.
// FlagOffTank marks a raid boss pull where a dps-role player tanked adds
// under a tank marker (1.9.11 R2). It is an in-app fight flag: the night
// file's fight flags stay the closed list, so result projection drops it.
const FlagOffTank = "offTank"

const (
	ReasonRoleVaries     = "role varies"
	ReasonLoneTank       = "no second tank to compare with"
	ReasonNotEnoughData  = "not enough measured data"
	ReasonLowCoverage    = "coverage below ranking minimum"
	reasonCorePartPrefix = "core part not measured: "
)

// scoredParts is the closed part list, in display order.
var scoredParts = []string{"output", "activity", "mechanics", "utility", "preparation"}

// CorePartReason names a core part the night never measured.
func CorePartReason(part string) string { return reasonCorePartPrefix + part }

// UnrankedReasons returns every value the scorer may emit, in a fresh slice.
func UnrankedReasons() []string {
	out := []string{ReasonRoleVaries, ReasonLoneTank, ReasonNotEnoughData, ReasonLowCoverage}
	for _, part := range scoredParts {
		out = append(out, CorePartReason(part))
	}
	return out
}

// KnownUnrankedReason reports whether s is one of UnrankedReasons.
func KnownUnrankedReason(s string) bool { return slices.Contains(UnrankedReasons(), s) }
