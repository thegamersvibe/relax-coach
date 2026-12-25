package model

// AdmissionGroupSize is the shared size evidence for segmentation and scoring.
// Observation never shrinks the server-reported size or changes fight identity.
// Fights computes ObservedGroupSize before releasing unselected event details.
func (f Fight) AdmissionGroupSize() int64 {
	return int64(max(f.GroupSize, f.ObservedGroupSize))
}

// AdmissionInstanceID retains a real fight instance, falling back only when absent.
func (f Fight) AdmissionInstanceID() int64 {
	if f.InstanceID != 0 {
		return f.InstanceID
	}
	return f.RunInstanceID
}

// AdmissionKind preserves cfg-listed raid admission for every fight in that run.
// In dungeons and unlisted instances only this fight supplies membership evidence.
// Only the run-context lookup and fights read outside any run (RunContext
// false: score-only builders, JSON round trips) take the size-0 listed-raid
// answer. Inside a run the guard left unlisted, a fight with no size evidence
// reads as the unlisted map would (unknown).
func (f Fight) AdmissionKind(classify func(int64, int64) (RunKind, bool)) (RunKind, bool) {
	if f.RunInstanceID != 0 {
		kind, listed := classify(f.RunInstanceID, 0)
		if listed && kind == RunRaid {
			return kind, listed
		}
	}
	size := f.AdmissionGroupSize()
	kind, listed := classify(f.AdmissionInstanceID(), size)
	if f.RunContext && f.RunInstanceID == 0 && size <= 0 && listed && kind == RunRaid {
		return RunUnknown, false
	}
	return kind, listed
}

// RaidAdmitted reports whether a boss is itself admitted as a raid fight, the
// one condition for a raid run whose kind only the size inferred. A listed
// dungeon's boss admits no raid, trash supplies none, and neither does a boss
// with no size evidence (reports 0, nobody acting): the run context alone
// would answer raid for it.
func RaidAdmitted(fights []Fight, classify func(int64, int64) (RunKind, bool)) bool {
	for _, f := range fights {
		if f.Boss && f.AdmissionGroupSize() > 0 {
			if kind, _ := f.AdmissionKind(classify); kind == RunRaid {
				return true
			}
		}
	}
	return false
}
