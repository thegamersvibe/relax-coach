package upload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"
	"time"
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
	// client knows only that the raw log was accepted: no claim about whether
	// or when the site scores or publishes a night (#163 c; a raw the site
	// already had may be scored).
	UploadOnlyDone = "Combat log uploaded and confirmed."
	// UploadOnlyOff refuses an upload-only input while server scoring is off.
	UploadOnlyOff = "Upload log is not available in this version. Process the log on this PC."
	// UploadOnlyRemoved is the notice when a build with server scoring off
	// loads an upload-only job a build with it on queued.
	UploadOnlyRemoved = "An upload-only job from a newer version was removed; process the log on this PC. The local combat log is kept."
	// UploadOnlyMembersOnly refuses an upload-only job the site no longer
	// lets this device send: only a guild member (member, officer or admin)
	// uploads a log for the server to score.
	UploadOnlyMembersOnly = "Only guild members can upload raid logs for the server to process. The upload-only job was removed; process the log on this PC. The local combat log is kept."
	// UploadOnlyScoredQueued refuses an upload-only request for a log whose
	// scored upload (night files and the same raw log) is already queued.
	UploadOnlyScoredQueued = "This combat log is already queued with the night files scored on this PC; it uploads with them. Nothing was changed."
	// UploadOnlySiteOff is the Settings reason and the Upload log refusal in a
	// build with the switch on while the site does not say server scoring is on.
	UploadOnlySiteOff = "Upload log is off until the site scores uploaded logs. Process the log on this PC."
	// UploadOnlySiteOffRemoved is the notice when the site answers off with an
	// upload-only job queued.
	UploadOnlySiteOffRemoved = "The site is not scoring uploaded logs, so the upload-only job was removed; process the log on this PC. The local combat log is kept."
	// UploadOnlySiteHeld is the status while an upload-only job waits for the
	// site to say whether it scores uploaded logs (unknown): kept, not sent.
	UploadOnlySiteHeld = "Waiting for the site to say whether it scores uploaded logs. The upload-only job is kept and not sent yet; process the log on this PC if you need it now."
	// RemovedLogChanged refuses Score on this PC when the file at the removed
	// job's path is not the log that was queued.
	RemovedLogChanged = "The log file changed since upload; open it again."
	// MeRefreshInterval limits the /me that Wake and Retry ask for with
	// nothing queued (so Upload log can appear once the site turns it on):
	// Wake only when no /me was asked for that long (it never bypasses a
	// cooldown), Retry (an owner action) at most once per interval.
	MeRefreshInterval = 30 * time.Second
)

// askMeLocked numbers a /me request and names the device link it asks for
// (an answer is applied only while that link is current); applyMeLocked
// reports whether its answer is the newest so far (and records it, with the
// answer or its failure), so answers apply in request order.
func (m *Manager) askMeLocked() (uint64, uint64) {
	m.meAsked++
	m.lastMe = m.now()
	return m.meAsked, m.linkLocked()
}

func (m *Manager) applyMeLocked(seq uint64, identity Identity, err error) bool {
	if seq < m.meApplied {
		return false
	}
	m.meApplied = seq
	m.meIdentity, m.meErr, m.meAt = identity, err, m.now()
	return true
}

// errLinkChanged: a /me answer or an upload-only send belongs to a device
// link that is no longer the current one.
var errLinkChanged = errors.New("The site link changed. Try again with the new link.")

// linkLocked is the transport's device link generation (a Client's, which
// saveToken bumps; 0 for a transport without one). When the link changed
// since the applied /me, that answer (the role, the site's switch, the
// fallback) is the old link's: it is forgotten, so it decides no upload-only
// send, and the next pass asks /me again. A running upload-only transfer is
// the old link's too: it is stopped, as a site rollback stops it.
func (m *Manager) linkLocked() uint64 {
	gen := m.transportGen()
	if gen != m.meGen {
		m.meGen = gen
		m.meIdentity, m.meErr, m.meAt = Identity{}, errLinkChanged, time.Time{}
		m.site = siteUnknown
		m.status.Role, m.status.IsOfficer = "", false
		m.heldUntil = time.Time{}
		m.progress = "" // a transfer's progress is the old link's
		m.status.Revision++
		if m.serverScoring {
			m.stopUploadOnlyLocked()
		}
	}
	return gen
}

// transportGen is the transport's device link generation now, with no other
// effect: the worker reads it as each request goes out.
func (m *Manager) transportGen() uint64 {
	if l, ok := m.transport.(interface{ linkGeneration() uint64 }); ok {
		return l.linkGeneration()
	}
	return 0
}

// refreshLocked lets the next worker pass ask /me even with nothing queued:
// for Wake when no /me was asked within MeRefreshInterval, for Retry when
// Retry did not ask within it. Only a build with the switch on asks: the
// default build never reads the site's switch, so it keeps 1.9.7's Wake and
// Retry (no extra /me).
func (m *Manager) refreshLocked(retry bool) bool {
	if !m.serverScoring {
		return false
	}
	now := m.now()
	last := m.lastMe
	if retry {
		last = m.lastRetryMe
	}
	if !last.IsZero() && now.Sub(last) < MeRefreshInterval {
		return false
	}
	if retry {
		m.lastRetryMe = now
	}
	m.refreshMe = true
	return true
}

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

// uploadOnlyMemberKey carries the manager's send-time member check to the
// client: an upload-only input is sent only when it says the fresh /me answer
// was a guild member's (member, officer or admin).
type uploadOnlyMemberKey struct{}

// linkGenKey carries the device link whose /me allowed an upload-only send:
// the client refuses it after a relink.
type linkGenKey struct{}

// rawLinkKey is the device link an upload-only transfer started with: the
// client refuses its storage PUT once the link changed.
type rawLinkKey struct{}

// uploadOnly is a job that names its nights by the find pass (Found).
func uploadOnly(job queued) bool {
	return job.Input.Found != nil || job.RawInput != nil && job.RawInput.Found != nil
}

// ServerScoring reports whether this manager offers upload-only now: the
// build switch is on and this session's latest /me said the site's is on.
func (m *Manager) ServerScoring() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.linkLocked()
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

// MemberRole reports whether a /me role is a guild member's: member, officer
// or admin (the site's profiles.role values). Upload-only is every member's
// while the site's switch is on; any other or missing role is refused (fail
// closed).
func MemberRole(role string) bool {
	return role == "member" || role == "officer" || role == "admin"
}

// memberLocked is the newest applied /me's role (worker or Officer): a guild
// member's. It decides an upload-only send, not the worker's own answer,
// which a newer one may have superseded.
func (m *Manager) memberLocked() bool { return MemberRole(m.status.Role) }

// stopUploadOnlyLocked cancels a running upload-only pass after a newer /me
// no longer allows it (the switch is not on, or the role is not a member's):
// the worker then holds the job (unknown), removes it (off) or refuses it
// (demotion), and no further raw bytes go out.
func (m *Manager) stopUploadOnlyLocked() {
	if m.active == nil {
		return
	}
	for _, job := range m.state.Jobs {
		if job.ID == m.activeID && uploadOnly(job) {
			m.active()
			return
		}
	}
}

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
// queued upload-only jobs may now go out (on) or be removed (off).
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
	// Read before the switch changes: once it is on, no job counts as held,
	// and a job held while unknown would wait for an unrelated wake.
	queued := m.uploadOnlyQueuedLocked()
	m.site = next
	m.status.Revision++
	m.noticeLocked() // the queue's line may have changed: a stale event notice goes
	// Not on while an upload-only transfer runs: stop it, so it does not
	// finish after the site's rollback. Off removes the job (the notice and
	// Score on this PC); unknown holds it (fail closed: kept, not sent).
	if next != siteOn && m.serverScoring {
		m.stopUploadOnlyLocked()
	}
	if next != siteUnknown && queued && !m.closed {
		m.wakeLocked()
	}
}

// heldUploadOnlyLocked: a build with the switch on has an upload-only job
// waiting for the site's answer (unknown) or for its removal (off).
func (m *Manager) heldUploadOnlyLocked() bool {
	return m.site != siteOn && m.uploadOnlyQueuedLocked()
}

// uploadOnlyQueuedLocked: a build with the switch on has an upload-only job
// queued, whatever the site's switch says.
func (m *Manager) uploadOnlyQueuedLocked() bool {
	if !m.serverScoring {
		return false
	}
	for _, job := range m.state.Jobs {
		if pendingUploadOnly(job) {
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
// officer uses the Combat log box instead. The file's size, modification time
// and the job's digest at removal say whether the file there is still that log.
type removedLog struct {
	notice, path string
	size         int64
	mod          time.Time
	sha256       string
}

// keep records the first removed job's log (one button scores one log).
func (r *removedLog) keep(notice string, job queued) {
	if r.path != "" && r.notice == notice {
		return
	}
	in := job.Input
	if in.Path == "" && job.RawInput != nil {
		in = *job.RawInput
	}
	next := removedLog{notice: notice, path: in.Path, size: -1}
	if st, err := os.Stat(in.Path); err == nil && st.Mode().IsRegular() {
		next.size, next.mod = st.Size(), st.ModTime()
	}
	if in.Found == nil && job.RawInput != nil {
		in.Found = job.RawInput.Found
	}
	if in.Found != nil {
		next.sha256 = in.Found.Source.SHA256
	}
	*r = next
}

// unchanged reports whether the file at the path is still the removed log:
// same size and modification time, and the job's digest when it has one.
func (r removedLog) unchanged() bool {
	f, err := os.Open(r.path)
	if err != nil {
		return false
	}
	defer f.Close()
	return r.source().Check(f) == nil
}

func (r removedLog) source() RemovedLogSource {
	return RemovedLogSource{Path: r.path, Size: r.size, ModTime: r.mod, SHA256: r.sha256}
}

// RemovedLogSource is a removed upload-only job's combat log as it was at
// removal. Score on this PC scores exactly these bytes, or nothing: the file
// it opens must pass Check before and after it is scored, and only the first
// Size bytes are read.
type RemovedLogSource struct {
	Path    string
	Size    int64
	ModTime time.Time
	SHA256  string // the job's digest; empty when the job had none
}

// Check reports whether f (the file opened at Path) is still that log: a
// regular file of the same size and modification time whose first Size bytes
// have the job's digest. It reads through a section, so f's offset is kept.
func (r RemovedLogSource) Check(f *os.File) error {
	changed := errors.New(RemovedLogChanged)
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || r.Size < 0 || st.Size() != r.Size || !st.ModTime().Equal(r.ModTime) {
		return changed
	}
	if r.SHA256 == "" {
		return nil
	}
	if r.Size > RawMaxBytes {
		return changed
	}
	h := sha256.New()
	if n, err := io.Copy(h, io.NewSectionReader(f, 0, r.Size)); err != nil || n != r.Size {
		return changed
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), r.SHA256) {
		return changed
	}
	removedLogHashed(r.Path)
	// Look again after hashing: an append while the prefix was hashed changes
	// the size (or the modification time) and is refused here.
	if again, err := f.Stat(); err != nil || again.Size() != r.Size || !again.ModTime().Equal(r.ModTime) {
		return changed
	}
	return nil
}

// Scored reports whether the bytes scored (their SHA-256 in hex and their
// count, as the scoring read hashed them) are this log's: exactly Size bytes
// with the job's digest. The checks before and after scoring look at the file,
// not at what was scored, so only this binds the scored night to the job.
func (r RemovedLogSource) Scored(sha256Hex string, n int64) error {
	if r.Size < 0 || n != r.Size {
		return errors.New(RemovedLogChanged)
	}
	if r.SHA256 != "" && !strings.EqualFold(sha256Hex, r.SHA256) {
		return errors.New(RemovedLogChanged)
	}
	return nil
}

// removedLogHashed runs after Check hashed the file; tests use it to append
// to the file while it is checked.
var removedLogHashed = func(string) {}

// removedLocked is the removed job's log while its removal notice is shown.
func (m *Manager) removedLocked() string {
	if m.removed.path == "" || m.state.PackNotice != m.removed.notice {
		return ""
	}
	return m.removed.path
}

// TakeRemovedLog returns the removed upload-only job's log for "Score on this
// PC" and forgets it, so the action is offered once. The notice stays. A file
// at that path that is not the removed log (changed or replaced since) is
// refused with RemovedLogChanged.
func (m *Manager) TakeRemovedLog() (string, error) {
	src, err := m.TakeRemovedLogSource()
	return src.Path, err
}

// TakeRemovedLogSource is TakeRemovedLog with the size, modification time and
// digest the file was checked against, so the caller scores only those bytes
// (RemovedLogSource.Check). Path is "" when no removed log is known.
func (m *Manager) TakeRemovedLogSource() (RemovedLogSource, error) {
	m.mu.Lock()
	path := m.removedLocked()
	removed := m.removed
	m.removed = removedLog{}
	if path != "" {
		m.status.Revision++
	}
	m.mu.Unlock()
	if path == "" {
		return RemovedLogSource{}, nil
	}
	if !removed.unchanged() {
		return RemovedLogSource{}, errors.New(RemovedLogChanged)
	}
	return removed.source(), nil
}

// SetServerScoring overrides ServerScoringLive for tests; the app never calls it.
func (m *Manager) SetServerScoring(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.serverScoring = on
	m.status.Revision++
	m.noticeLocked()
}

// errUploadsOff: Officer refuses to ask the site while uploads are Off.
var errUploadsOff = errors.New("Uploads are off in Settings.")

// Officer asks the site for the linked device's role now: true only for an
// officer or admin (isOfficer and the role both say so, as the pack and night
// gates read it). The answer also refreshes Status.Role and IsOfficer.
// Officer is the only /me outside the upload worker (which checks Off on each
// pass): while uploads are Off it sends nothing and reports not-officer with
// errUploadsOff, so no caller makes an identity request (docs/raid/UPLOAD.md).
// Off also cancels an Officer /me already out, including its retries.
func (m *Manager) Officer(ctx context.Context) (bool, error) {
	if !m.transport.Linked() {
		return false, errors.New("Link this app before uploading.")
	}
	m.mu.Lock()
	if !m.enabledLocked() {
		m.mu.Unlock()
		return false, errUploadsOff
	}
	seq, gen := m.askMeLocked()
	// Off cancels this /me (its transfer and any retry backoff), so turning
	// uploads Off sends no further identity request for it.
	epoch := m.epoch
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	if m.officerStops == nil {
		m.officerStops = map[uint64]context.CancelFunc{}
	}
	m.officerStops[seq] = stop
	m.mu.Unlock()
	identity, err := m.transport.Me(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.officerStops, seq)
	// Uploads went Off (or Off and On again) while this /me was out: its
	// answer, or the cancel's error, is not applied and reports not-officer.
	if !m.enabledLocked() || epoch != m.epoch {
		return false, errUploadsOff
	}
	// The link changed while this /me was out: the answer is the old link's.
	if gen != m.linkLocked() {
		return false, errLinkChanged
	}
	// A newer /me already answered: it stands, and this call reports it.
	if !m.applyMeLocked(seq, identity, err) {
		if err != nil {
			return false, err
		}
		return m.status.IsOfficer && (m.status.Role == "officer" || m.status.Role == "admin"), nil
	}
	m.learnSiteLocked(identity, err)
	if err != nil {
		return false, err
	}
	m.status.Role, m.status.IsOfficer = identity.Role, identity.IsOfficer
	m.status.Revision++
	if m.notice.meFailed {
		m.notice = statusNotice{} // a /me answered: a failed /me's notice ends
	}
	if !m.memberLocked() {
		// A role outside the member set stops a running upload-only send; the
		// worker refuses it.
		m.stopUploadOnlyLocked()
	}
	return m.status.IsOfficer && (m.status.Role == "officer" || m.status.Role == "admin"), nil
}

// SiteOfficerNow reports whether the newest applied /me, for the current
// device link, said officer or admin (isOfficer and the role both) and was
// answered at most maxAge ago. It never asks the site (Officer does) and has
// no last-good fallback, unlike Status.IsOfficer: a failed newest /me, a
// relink (linkLocked forgets the old link's answer), an unlinked app, no
// answer yet or an older answer never grant. While uploads are Off it never
// grants either: an answer held from before Off does not open Raids.
func (m *Manager) SiteOfficerNow(maxAge time.Duration) bool {
	if maxAge <= 0 || !m.transport.Linked() {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.linkLocked()
	if !m.enabledLocked() {
		return false
	}
	if m.meErr != nil || m.meAt.IsZero() {
		return false
	}
	if age := m.now().Sub(m.meAt); age < 0 || age > maxAge {
		return false
	}
	return m.meIdentity.IsOfficer && (m.meIdentity.Role == "officer" || m.meIdentity.Role == "admin")
}

// refuseUploadOnlyLocked handles an upload-only job the send-time member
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
	s.PackNotice = UploadOnlyMembersOnly
	return m.saveLocked(s)
}

// pendingUploadOnly is the one predicate for a held upload-only job, shared by
// the held set (uploadOnlyQueuedLocked, heldUploadOnlyLocked), the queue line
// and pass selection (nextJobLocked): a stopped job is not pending, so it is
// never held, never makes an idle wake a full pass, and is never sent.
func pendingUploadOnly(j queued) bool { return uploadOnly(j) && !j.Stopped }
