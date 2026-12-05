package raidworker

import "time"

type DroppedSource struct {
	NightID string `json:"nightId"`
	RawHash string `json:"rawHash"`
}

type NightFailure struct {
	NightID       string    `json:"nightId"`
	Reason        string    `json:"reason"`
	Attempts      int       `json:"attempts"`
	NextRetry     time.Time `json:"nextRetry"`
	DroppedHashes []string  `json:"droppedHashes,omitempty"`
}

var failureReasons = []error{ErrConfig, ErrProtocol, ErrTransfer, ErrIntegrity, ErrRetry, ErrChanged, ErrMismatch, ErrBudget, ErrPackUnavailable, ErrMemory, ErrParseBudget, ErrMembership, errPartsPending, errNotFound}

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
		if err == allowed {
			f.Reason = allowed.Error()
			break
		}
	}
	if f.Attempts < 1_000_000 {
		f.Attempts++
	}
	delay := time.Minute
	for i := 1; i < f.Attempts && delay < time.Hour; i++ {
		delay *= 2
	}
	if delay > time.Hour {
		delay = time.Hour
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
