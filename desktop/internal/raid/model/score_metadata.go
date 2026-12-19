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

// ExcludedParts reports explicit exclusions only if no pull measured the
// part. In particular, one missed opportunity cannot hide a measured zero.
func (n NightScore) ExcludedParts() []string {
	out := []string{}
	measured := map[string]bool{}
	for _, f := range n.Fights {
		if n.MetadataSkipped[f.FightID] {
			continue
		}
		out = append(out, f.ExcludedParts()...)
		for _, p := range f.Parts {
			if p.Tenths.Present {
				measured[p.Name] = true
			}
		}
	}
	out = slices.DeleteFunc(out, func(name string) bool { return measured[name] })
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
	ReasonRoleVaries    = "role varies"
	ReasonLoneTank      = "no second tank to compare with"
	ReasonNotEnoughData = "not enough measured data"
	ReasonLowCoverage   = "coverage below ranking minimum"
	// ReasonNoKills: the officers' Kills only night score (scoring 1.10.5
	// section 12) and no boss kill of this player counted tonight.
	ReasonNoKills        = "no boss kill counted tonight"
	reasonCorePartPrefix = "core part not measured: "
)

// scoredParts is the closed part list, in display order.
var scoredParts = []string{"output", "activity", "mechanics", "utility", "preparation"}

// CorePartReason names a core part the night never measured.
func CorePartReason(part string) string { return reasonCorePartPrefix + part }

// NoRankFormUnclear is the display text of a dps or healer night whose output
// was not scored on any pull because every candidate pull was form-unclear
// (1.9.12 bear lookup, hermes ruling 15 Dec). Display only: the night's
// UnrankedReason stays CorePartReason("output").
const NoRankFormUnclear = "No rank: output couldn't be scored on any pull (form unclear)"

// OutputFormUnclearOnEveryPull reports that case: the night is unranked for a
// missing output core part, and every pull where output was tried (an output
// part with evidence) was not applicable for unclear form, at least one. A
// pull where nothing was tried (partial, unobserved) is not a candidate. A
// tank night never gets this reason (its core part is mechanics).
func (n NightScore) OutputFormUnclearOnEveryPull() bool {
	if n.UnrankedReason != CorePartReason("output") {
		return false
	}
	unclear := 0
	for _, f := range n.Fights {
		if n.MetadataSkipped[f.FightID] {
			continue
		}
		for _, p := range f.Parts {
			if p.Name != "output" || p.Evidence.Text == "" {
				continue
			}
			if !p.OutputNotApplicable() {
				return false
			}
			unclear++
		}
	}
	return unclear > 0
}

// UnrankedReasons returns every value the scorer may emit, in a fresh slice.
func UnrankedReasons() []string {
	out := []string{ReasonRoleVaries, ReasonLoneTank, ReasonNotEnoughData, ReasonLowCoverage, ReasonNoKills}
	for _, part := range scoredParts {
		out = append(out, CorePartReason(part))
	}
	return out
}

// KnownUnrankedReason reports whether s is one of UnrankedReasons.
func KnownUnrankedReason(s string) bool { return slices.Contains(UnrankedReasons(), s) }
