package raidworker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Pending publications contain identities only, never expiring capabilities.
type publication struct {
	NightID string `json:"nightId,omitempty"`
	Runs    int    `json:"runs"`
	// Engine is the worker build that journaled this publication (Version).
	// An entry without one predates the field.
	Engine string `json:"engine,omitempty"`
	// Config is the score config the night was built under (configIdentity:
	// rules revision and sha256, baseline version and sha256). An entry
	// without one predates the field.
	Config string `json:"config,omitempty"`

	// Conflict: written by an earlier build when a 409 start met an original
	// with these bytes and finish answered not_found. No longer written (that
	// case now retires as app_version_kept, merge.go); still read: not_found
	// on a flagged entry rebuilds it, and the rebuild settles it.
	Conflict bool `json:"conflict,omitempty"`
	// ConflictReason: why a 409 start kept this entry pending. Written as
	// "baseline_match" when the original holding these exact bytes is not
	// an input (a baseline: a worker's earlier merged output, not this
	// intent's row), before finish is asked for it. Finish answers for the
	// raw hash and complete only for this token's own row, so its complete
	// then names this token's earlier version of the same bytes, never this
	// publication: the entry retires as worker_version_kept, not merged
	// (merge.go on the 409, worker.go on reconciliation). Any other answer
	// keeps the entry pending (forbidden and not_found retire it on
	// reconciliation as usual). Only "baseline_match" authorizes that
	// retirement: any other value (a later build's) keeps the entry pending
	// on complete, reported as upload_conflict (worker.go). Empty is
	// omitted, so an entry without one is written as main writes it; older
	// builds ignore the unknown key and read the entry as an ordinary one.
	ConflictReason string `json:"conflictReason,omitempty"`
	// StartUnacked: start was sent for this entry and the site has not
	// acknowledged it yet. Saved true before start is sent; cleared (saved
	// false, so omitted) only by an accepted start reply (200 complete, or 200
	// pending with uploads) or by a 409 whose originals read succeeded and
	// classified the matching original (merge.go). A lost reply, a 409 whose
	// reply was lost or whose originals read failed, and any other start error
	// leave it set. While it is set a hash-only finish complete is not proof
	// of this publication (it can be this token's earlier version of the same
	// bytes): reconciliation rebuilds the night instead (worker.go), so start
	// re-establishes the identity. Empty is omitted, so an entry without it
	// is written as main writes it; journals from main and earlier builds
	// read unchanged (no key: settled on complete as before), and older
	// builds ignore the unknown key.
	StartUnacked bool `json:"startUnacked,omitempty"`
}

// collisionBaselineMatch is ConflictReason for a 409 whose matching original
// is a baseline (merge.go).
const collisionBaselineMatch = "baseline_match"

func (p *publication) UnmarshalJSON(b []byte) error {
	// Read the pre-r1 hash-only journal. Such entries can still settle, but
	// cannot reconstruct missing uploads without a recorded night identity.
	if string(b) == "true" {
		return nil
	}
	type plain publication
	var v plain
	if json.Unmarshal(b, &v) != nil || v.NightID != "" && !validHash(v.NightID) || v.Runs < 0 {
		return ErrLocal
	}
	*p = publication(v)
	return nil
}

type state struct {
	dir      string
	pending  map[string]publication
	failures map[string]NightFailure
	// scored holds the raw hashes this run retired as server_scored, in
	// memory only: a hash-only legacy entry has no night to hold, so a rebuild
	// of its night in the same run must not send finish for it again.
	scored map[string]bool
}

func openState(dir string) (*state, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, ErrLocal
	}
	st, e := os.Lstat(dir)
	if e != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return nil, ErrLocal
	}
	s := &state{dir: dir, pending: map[string]publication{}, failures: map[string]NightFailure{}}
	if e := readState(dir, "pending.json", &s.pending); e != nil {
		return nil, e
	}
	if e := readState(dir, "failures.json", &s.failures); e != nil {
		return nil, e
	}
	if s.pending == nil || s.failures == nil {
		return nil, ErrLocal
	}
	for id, f := range s.failures {
		if !validHash(id) || f.NightID != id || !validFailureReason(f.Reason) || (f.Field != "" && !validDifferenceField(f.Field)) || (f.Reason == ErrTrimDifference.Error() && f.Field == "") || f.Attempts < 1 || f.NextRetry.IsZero() || len(f.DroppedHashes) > maxSources {
			return nil, ErrLocal
		}
		for _, h := range f.DroppedHashes {
			if !validHash(h) {
				return nil, ErrLocal
			}
		}
	}
	for h := range s.pending {
		if !validHash(h) {
			return nil, ErrLocal
		}
	}
	return s, nil
}

const maxStateBytes = 1 << 20

func readState(dir, name string, out any) error {
	b, e := readRegular(filepath.Join(dir, name), maxStateBytes)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil || len(b) > maxStateBytes || json.Unmarshal(b, out) != nil {
		return ErrLocal
	}
	return nil
}
func (s *state) save() error         { return s.saveJSON("pending.json", s.pending) }
func (s *state) saveFailures() error { return s.saveJSON("failures.json", s.failures) }
func (s *state) saveJSON(target string, value any) error {
	b, e := json.Marshal(value)
	if e != nil || len(b) > maxStateBytes {
		return ErrLocal
	}
	f, e := os.CreateTemp(s.dir, ".journal-")
	if e != nil {
		return ErrLocal
	}
	name := f.Name()
	defer os.Remove(name)
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil || ce != nil {
		return ErrLocal
	}
	if os.Rename(name, filepath.Join(s.dir, target)) != nil {
		return ErrLocal
	}
	d, e := os.Open(s.dir)
	if e != nil {
		return ErrLocal
	}
	defer d.Close()
	if d.Sync() != nil {
		return ErrLocal
	}
	return nil
}

// Called only under the process lock. Crash residue is owned temporary work,
// never operator-provided packs, credentials, or arbitrary state-dir files.
func (s *state) clean() error {
	entries, e := os.ReadDir(s.dir)
	if e != nil {
		return ErrLocal
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "work-") {
			if os.RemoveAll(filepath.Join(s.dir, entry.Name())) != nil {
				return ErrLocal
			}
		}
	}
	return nil
}
