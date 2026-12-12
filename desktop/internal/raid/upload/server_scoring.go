package upload

import (
	"context"
	"errors"
)

// ServerScoringLive (server_scoring_off.go / server_scoring_live.go) is the
// build switch for upload-only. A build with it on still offers upload-only
// only while the site says so: /api/companion/me's serverScoring (the site's
// server_scoring_publish setting), read fresh this session. Unknown (no answer
// yet, the last /me failed, or it answered neither true nor false) and off are
// not offered (fail closed). The answer is never saved, so a restart waits for
// a new one.
//
// A queued upload-only job when the site answers an explicit false is removed
// with a notice that stays, as a build with the switch off removes one at load
// (#157): the site will not score it, and the officer is told to process the
// log on this PC. Anything else is not an answer: a failed /me, or a /me whose
// serverScoring is missing, null or another type (the site could not read its
// switch). The job is held (not sent, not removed), /me is asked again with
// the usual backoff, and the job goes out once /me answers on.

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
	// UploadOnlySiteOff is the Settings reason and the Upload log refusal in a
	// build with the switch on while the site does not say server scoring is on.
	UploadOnlySiteOff = "Upload log is off until the site scores uploaded logs. Process the log on this PC."
	// UploadOnlySiteOffRemoved is the notice when the site answers off with an
	// upload-only job queued.
	UploadOnlySiteOffRemoved = "The site is not scoring uploaded logs, so the upload-only job was removed; process the log on this PC. The local combat log is kept."
)

// siteSwitch is the site's server_scoring_publish switch as this session's
// latest /me answered it.
type siteSwitch uint8

const (
	siteUnknown siteSwitch = iota // no answer yet, the last /me failed, or it was neither true nor false
	siteOn
	siteOff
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

// ServerScoring reports whether this manager offers upload-only now: the
// build switch is on and this session's latest /me said the site's is on.
func (m *Manager) ServerScoring() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.offerLocked()
}

// UploadOnlyBuild reports the build switch alone (ServerScoringLive, or the
// test override), with no site answer.
func (m *Manager) UploadOnlyBuild() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.serverScoring
}

func (m *Manager) offerLocked() bool { return m.serverScoring && m.site == siteOn }

// noteLocked is Settings' short reason upload-only is not offered: only in a
// build with the switch on (the default build's Settings is unchanged).
func (m *Manager) noteLocked() string {
	if m.serverScoring && m.site != siteOn {
		return UploadOnlySiteOff
	}
	return ""
}

// learnSiteLocked records a /me answer: on for true, off for an explicit
// false, unknown for a failure or any other value. It wakes the worker when
// held upload-only jobs may now go out or be removed.
func (m *Manager) learnSiteLocked(identity Identity, err error) {
	next := siteUnknown
	if err == nil && identity.ServerScoring {
		next = siteOn
	} else if err == nil && identity.ServerScoringOff {
		next = siteOff
	}
	if next == m.site {
		return
	}
	m.site = next
	m.status.Revision++
	if next != siteUnknown && m.heldUploadOnlyLocked() && !m.closed {
		m.wakeLocked()
	}
}

// heldUploadOnlyLocked: a build with the switch on has an upload-only job
// waiting for the site's answer (unknown) or for its removal (off).
func (m *Manager) heldUploadOnlyLocked() bool {
	if !m.serverScoring || m.site == siteOn {
		return false
	}
	for _, job := range m.state.Jobs {
		if uploadOnly(job) {
			return true
		}
	}
	return false
}

// dropUploadOnlyLocked removes every upload-only job after the site answered
// off (a started transfer is retired, so its site copy is abandoned once); the
// notice stays, and the local logs are kept.
func (m *Manager) dropUploadOnlyLocked() (bool, error) {
	s := m.state
	jobs := make([]queued, 0, len(s.Jobs))
	dropped := false
	var removed removedLog
	for _, j := range s.Jobs {
		if !uploadOnly(j) {
			jobs = append(jobs, j)
			continue
		}
		dropped = true
		removed.keep(UploadOnlySiteOffRemoved, j)
		if j.Started {
			retireJob(&s, j)
		}
	}
	if !dropped {
		return false, nil
	}
	s.Jobs = jobs
	s.PackNotice = UploadOnlySiteOffRemoved
	if err := m.saveLocked(s); err != nil {
		return true, err
	}
	m.removed = removed
	return true, nil
}

// removedLog is the combat log of a removed upload-only job and the notice
// that reported the removal. It is kept in memory only, beside the saved
// notice: after a restart the notice stays and the path is gone, so the
// officer uses the Combat log box instead.
type removedLog struct{ notice, path string }

// keep records the first removed job's log (one button scores one log).
func (r *removedLog) keep(notice string, job queued) {
	if r.path != "" && r.notice == notice {
		return
	}
	path := job.Input.Path
	if path == "" && job.RawInput != nil {
		path = job.RawInput.Path
	}
	*r = removedLog{notice: notice, path: path}
}

// removedLocked is the removed job's log while its removal notice is shown.
func (m *Manager) removedLocked() string {
	if m.removed.path == "" || m.state.PackNotice != m.removed.notice {
		return ""
	}
	return m.removed.path
}

// TakeRemovedLog returns the removed upload-only job's log for "Score on this
// PC" and forgets it, so the action is offered once. The notice stays.
func (m *Manager) TakeRemovedLog() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	path := m.removedLocked()
	m.removed = removedLog{}
	if path != "" {
		m.status.Revision++
	}
	return path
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
	m.mu.Lock()
	m.learnSiteLocked(identity, err)
	if err != nil {
		m.mu.Unlock()
		return false, err
	}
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
