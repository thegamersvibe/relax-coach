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
