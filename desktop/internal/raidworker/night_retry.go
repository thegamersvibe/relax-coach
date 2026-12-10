package raidworker

import (
	"errors"
	"time"
)

type DroppedSource struct {
	NightID string `json:"nightId"`
	RawHash string `json:"rawHash"`
}

type NightFailure struct {
	NightID       string    `json:"nightId"`
	Reason        string    `json:"reason"`
	Field         string    `json:"field,omitempty"`
	Attempts      int       `json:"attempts"`
	NextRetry     time.Time `json:"nextRetry"`
	DroppedHashes []string  `json:"droppedHashes,omitempty"`
}

var failureReasons = []error{ErrConfig, ErrProtocol, ErrTransfer, ErrIntegrity, ErrRetry, ErrChanged, ErrMismatch, ErrBudget, ErrPackUnavailable, ErrPipelineNight, ErrPackBuild, ErrPackLimit, ErrMemory, ErrParseBudget, ErrMembership, ErrNightIdentity, ErrTrimDifference, errUploadConflict, errPartsPending, errNotFound}

func validFailureReason(reason string) bool {
	for _, e := range failureReasons {
		if reason == e.Error() {
			return true
		}
	}
	return false
}

func (s *state) failNight(id string, err error, drops []DroppedSource) (NightFailure, error) {
	f := s.failures[id]
	f.NightID, f.Reason = id, ErrRetry.Error()
	for _, allowed := range failureReasons {
		if errors.Is(err, allowed) {
			f.Reason = allowed.Error()
			break
		}
	}
	f.Field = ""
	var difference *trimDifference
	if errors.As(err, &difference) {
		f.Field = difference.Field
	}
	if f.Attempts < 1_000_000 {
		f.Attempts++
	}
	// A changed trimmed identity and the pipeline pack refusals are
	// deterministic for the same source bytes: wait up to a day between tries.
	cap := time.Hour
	switch f.Reason {
	case ErrNightIdentity.Error(), ErrPipelineNight.Error(), ErrPackBuild.Error(), ErrPackLimit.Error():
		cap = 24 * time.Hour
	}
	delay := time.Minute
	for i := 1; i < f.Attempts && delay < cap; i++ {
		delay *= 2
	}
	if delay > cap {
		delay = cap
	}
	f.NextRetry = time.Now().UTC().Add(delay)
	f.DroppedHashes = nil
	for _, d := range drops {
		if d.NightID == id {
			f.DroppedHashes = append(f.DroppedHashes, d.RawHash)
		}
	}
	s.failures[id] = f
	return f, s.saveFailures()
}

func (s *state) clearFailure(id string) error {
	if _, ok := s.failures[id]; !ok {
		return nil
	}
	delete(s.failures, id)
	return s.saveFailures()
}
