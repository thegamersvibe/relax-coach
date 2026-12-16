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
// answer. Inside any other run (unlisted, or a listed dungeon) a fight with
// no size evidence reads as the unlisted map would (unknown): an empty pull
// of a listed raid inside a dungeon run is no raid fight.
func (f Fight) AdmissionKind(classify func(int64, int64) (RunKind, bool)) (RunKind, bool) {
	if f.RunInstanceID != 0 {
		kind, listed := classify(f.RunInstanceID, 0)
		if listed && kind == RunRaid {
			return kind, listed
		}
	}
	size := f.AdmissionGroupSize()
	kind, listed := classify(f.AdmissionInstanceID(), size)
	if f.RunContext && size <= 0 && listed && kind == RunRaid {
		return RunUnknown, false
	}
	return kind, listed
}
