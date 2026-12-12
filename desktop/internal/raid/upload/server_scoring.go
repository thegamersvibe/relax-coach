package upload

import (
	"context"
	"errors"
)

// ServerScoringLive is the release switch for upload-only: the app names the
// nights with the find pass and sends the raw log alone, and the site's worker
// scores it. Off in this release: the site publishes no worker score until its
// server_scoring_publish setting is on, which no device-readable route exposes,
// so an upload-only night would never get a published score. Off keeps the
// 1.9.7 behavior: local scoring, night files and the raw upload. A later
// release turns it on once the site publishes worker scores.
const ServerScoringLive = false

const (
	// UploadOnlyDone is the one status line after an upload-only job. The
	// client knows only that the raw log was accepted: no claim that or when
	// the site scores or publishes a night (#163 c).
	UploadOnlyDone = "Combat log uploaded and confirmed. The site has not scored it yet; its nights appear on the site only if the site can score them."
	// UploadOnlyOff refuses an upload-only input while server scoring is off.
	UploadOnlyOff = "Upload log is not available in this version. Process the log on this PC."
	// UploadOnlyRemoved is the notice when a build with server scoring off
	// loads an upload-only job a build with it on queued.
	UploadOnlyRemoved = "An upload-only job from a newer version was removed; process the log on this PC. The local combat log is kept."
	// UploadOnlyOfficersOnly refuses an upload-only job the site no longer
	// lets this device send: only officers upload a log for the server to score.
	UploadOnlyOfficersOnly = "Only officers can upload raid logs for the server to process. The upload-only job was removed; process the log on this PC. The local combat log is kept."
	// UploadOnlyScoredQueued refuses an upload-only request for a log whose
	// scored upload (night files and the same raw log) is already queued.
	UploadOnlyScoredQueued = "This combat log is already queued with the night files scored on this PC; it uploads with them. Nothing was changed."
)

// serverScoringKey carries the manager's switch to the client: an upload-only
// input is sent only when it says server scoring is on.
type serverScoringKey struct{}

// uploadOnlyOfficerKey carries the manager's send-time officer check to the
// client: an upload-only input is sent only when it says the fresh /me answer
// was an officer's or an admin's.
type uploadOnlyOfficerKey struct{}

// uploadOnly is a job that names its nights by the find pass (Found).
func uploadOnly(job queued) bool {
	return job.Input.Found != nil || job.RawInput != nil && job.RawInput.Found != nil
}

// ServerScoring reports whether this manager offers upload-only.
func (m *Manager) ServerScoring() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.serverScoring
}

// SetServerScoring overrides ServerScoringLive for tests; the app never calls it.
func (m *Manager) SetServerScoring(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.serverScoring = on
	m.status.Revision++
}

// Officer asks the site for the linked device's role now: true only for an
// officer or admin (isOfficer and the role both say so, as the pack and night
// gates read it). The answer also refreshes Status.Role and IsOfficer.
func (m *Manager) Officer(ctx context.Context) (bool, error) {
	if !m.transport.Linked() {
		return false, errors.New("Link this app before uploading.")
	}
	identity, err := m.transport.Me(ctx)
	if err != nil {
		return false, err
	}
	m.mu.Lock()
	m.status.Role, m.status.IsOfficer = identity.Role, identity.IsOfficer
	m.status.Revision++
	m.mu.Unlock()
	return identity.IsOfficer && (identity.Role == "officer" || identity.Role == "admin"), nil
}

// refuseUploadOnlyLocked handles an upload-only job the send-time officer
// check refused: it leaves the queue (a started transfer is retired, so its
// site copy is abandoned once), and the refusal stays as the queue notice,
// which Settings shows with or without a Raids view. The local log is kept.
func (m *Manager) refuseUploadOnlyLocked(job queued) error {
	s := m.state
	if job.Started {
		retireJob(&s, job)
	}
	jobs := make([]queued, 0, len(s.Jobs))
	for _, j := range s.Jobs {
		if j.ID != job.ID {
			jobs = append(jobs, j)
		}
	}
	s.Jobs = jobs
	s.PackNotice = UploadOnlyOfficersOnly
	return m.saveLocked(s)
}
