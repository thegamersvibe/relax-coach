package upload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"
)

const NoticeText = "Relax Coach uploads your raid combat log to the guild site so officers can review the night. Only officers can see it. Turn off in Settings."

// Transport keeps the worker independent of the writer and the native window.
type Transport interface {
	Linked() bool
	Me(context.Context) (Identity, error)
	UploadNight(context.Context, NightFile) (NightResult, error)
	UploadRaw(context.Context, RawInput) error
	AbandonRaw(context.Context, string) error
}
type Status struct {
	Linked, Enabled, Busy, IsOfficer bool
	// ServerScoring offers upload-only: the build switch (ServerScoringLive)
	// is on and this session's /me said the site's server scoring is on.
	ServerScoring bool
	// UploadOnlyNote is Settings' short reason upload-only is not offered in
	// a build with the switch on; empty in the default build.
	UploadOnlyNote string
	Role, Message  string
	// PackMessage: nights an automatic new score left out, then the browse
	// pack or removal notice.
	PackMessage string
	// RemovedLog is the combat log of the upload-only job whose removal
	// PackMessage reports (UploadOnlyRemoved or UploadOnlySiteOffRemoved):
	// the log stays on disk, and Settings and the Raids page offer to score it
	// on this PC. Session only; empty once TakeRemovedLog used it, once another
	// notice replaced the removal's, and after a restart.
	RemovedLog string
	Pending    int
	Revision   uint64
}
type queued struct {
	NightsDone       []string          `json:"nightsDone,omitempty"` // current accepted keys for older readers
	NightsAccepted   map[string]string `json:"nightsAccepted,omitempty"`
	NightsCarried    []string          `json:"nightsCarried,omitempty"` // ids in NightsAccepted whose bytes here the site does not have (carriedNight)
	PacksOwed        []NightFile       `json:"packsOwed,omitempty"`     // accepted nights of the shorter log whose pack has not arrived (owePacks)
	PacksDone        []string          `json:"packsDone,omitempty"`
	PackFormat       int               `json:"packFormat,omitempty"` // legacy job-wide selection
	PackFormats      map[string]int    `json:"packFormats,omitempty"`
	PackFailures     int               `json:"packFailures,omitempty"`
	PackRetryStarted time.Time         `json:"packRetryStarted,omitempty"`
	PackRebuilt      []string          `json:"packRebuilt,omitempty"`
	PackLegacyProbe  []string          `json:"packLegacyProbe,omitempty"`
	PacksFailed      []string          `json:"packsFailed,omitempty"`
	ID               string
	Input            RawInput
	Started          bool      `json:"started,omitempty"`
	Stopped          bool      `json:"stopped,omitempty"`
	Failures         int       `json:"failures,omitempty"`
	RawInput         *RawInput `json:"rawInput,omitempty"` // frozen manifest inputs once started
	RawDone          bool      `json:"rawDone,omitempty"`
	RetryAfter       time.Time `json:"retryAfter,omitempty"`
	Verifying        bool      `json:"verifying,omitempty"`
	VerifyPolls      int       `json:"verifyPolls,omitempty"`
	// StartPrep is the prep choice of this job's successful start (nil
	// inside: none, as after the prep-less conflict retry). Verification,
	// summary validation and the receipt use it, never a rebuilt choice.
	// Absent in jobs saved before 1.9.11 (and by older readers dropped on
	// their next save): such a job's next pass starts once to derive it.
	StartPrep *startPrep `json:"startPrep,omitempty"`
}
type uploadState struct {
	PackFormatOneUntil map[string]time.Time `json:"packFormatOneUntil,omitempty"`
	PackNotice         string               `json:"packNotice,omitempty"`
	Enabled            *bool                `json:"enabled,omitempty"`
	LeftOut            []leftOutLog         `json:"leftOut,omitempty"`
	NoticeSeen         bool                 `json:"noticeSeen"`
	Jobs               []queued             `json:"jobs"`
	Abandon            []string             `json:"abandon,omitempty"`
	QuotaUntil         time.Time            `json:"quotaUntil,omitempty"`
}
type Manager struct {
	mu              sync.Mutex
	dir             string
	transport       Transport
	state           uploadState
	status          Status       // Message is never stored: Status derives it (statusRows)
	notice          statusNotice // the one stored event notice (see statusNotice)
	progress        string       // the running transfer's progress line, while activeID runs
	ctx             context.Context
	cancel          context.CancelFunc
	active          context.CancelFunc
	activeID        string
	kick            chan struct{}
	started, closed bool
	wg              sync.WaitGroup
	now             func() time.Time
	packBuilder     func(context.Context, RawInput, NightFile) ([]PackInput, error)
	rescorer        func(context.Context, RawInput) (RawInput, []string, error)
	serverScoring   bool                          // build switch (ServerScoringLive or a test override)
	site            siteSwitch                    // the site's switch as this session's latest /me answered it
	removed         removedLog                    // the removed upload-only job's log, this session only
	retryBase       time.Duration                 // first backoff delay (a minute; tests shorten it)
	meAsked         uint64                        // /me requests started (worker and Officer), in order
	meApplied       uint64                        // the latest request whose answer was applied
	refreshMe       bool                          // Wake or Retry asked for a fresh /me with nothing queued
	lastMe          time.Time                     // when the latest /me was asked
	lastRetryMe     time.Time                     // when Retry last asked for a fresh /me
	heldUntil       time.Time                     // a held upload-only job's /me backoff: ordinary wakes wait for it
	retryAt         time.Time                     // the worker's retry deadline (row "backoff"), stamped below
	retrySeq        uint64                        // counts deadlines set: an equal later deadline is a new one
	retryGen        uint64                        // the link generation the deadline was set under
	retryEpoch      uint64                        // the enablement epoch the deadline was set under
	epoch           uint64                        // enablement epoch: each disable->enable starts a new one
	noticeSeq       uint64                        // the last event notice's id
	meIdentity      Identity                      // the newest applied /me answer (worker or Officer)
	meErr           error                         // the newest applied /me's failure, if it failed
	meAt            time.Time                     // when the newest applied /me answered (SiteOfficerNow's age)
	meGen           uint64                        // the device link the applied answer belongs to (linkLocked)
	officerStops    map[uint64]context.CancelFunc // Officer /me requests out now: Off cancels them
}

func NewManager(dir string, t Transport) (*Manager, error) {
	return newManager(dir, t, ServerScoringLive)
}

// newManager is NewManager with the server-scoring switch given, so a test
// loads a queue as a build with the switch on or off would.
func newManager(dir string, t Transport, serverScoring bool) (*Manager, error) {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{dir: dir, transport: t, ctx: ctx, cancel: cancel, kick: make(chan struct{}, 1), now: time.Now, serverScoring: serverScoring, retryBase: time.Minute}
	p := filepath.Join(dir, "upload-state.json")
	st, err := os.Lstat(p)
	if err == nil {
		if !st.Mode().IsRegular() || st.Size() > maxQueueBytes {
			cancel()
			return nil, errors.New("Upload state cannot be read safely; uploads are paused.")
		}
		b, e := os.ReadFile(p)
		if e != nil || json.Unmarshal(b, &m.state) != nil || len(m.state.Jobs) > 20 {
			cancel()
			return nil, errors.New("Upload state cannot be read; uploads are paused.")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		cancel()
		return nil, errors.New("Upload state cannot be read; uploads are paused.")
	}
	// Reconcile snapshots saved before raid-only admission before any worker starts.
	s := m.state
	s.Jobs = make([]queued, 0, len(m.state.Jobs))
	changed := false
	for _, job := range m.state.Jobs {
		nights := raidNightFiles(job.Input.Nights)
		if len(nights) != len(job.Input.Nights) {
			changed = true
		}
		if len(nights) == 0 && job.Input.Found == nil {
			changed = true
			continue
		}
		// An upload-only job a build with server scoring on queued (a
		// downgrade): this build never sends one. The local log is kept.
		if !serverScoring && uploadOnly(job) {
			changed = true
			s.PackNotice = UploadOnlyRemoved
			m.removed.keep(UploadOnlyRemoved, job)
			continue
		}
		job.Input.Nights = nights
		s.Jobs = append(s.Jobs, job)
	}
	if changed {
		if err := m.saveLocked(s); err != nil {
			cancel()
			return nil, err
		}
	}
	m.cleanPrepLocked(prepStaleAge)
	return m, nil
}
func (m *Manager) enabledLocked() bool { return m.state.Enabled == nil || *m.state.Enabled }
func (m *Manager) saveLocked(s uploadState) error {
	b, err := json.Marshal(s)
	if err != nil || int64(len(b)) > maxQueueBytes {
		return errors.New("Upload queue is full. Keep the local files and retry later.")
	}
	if err = privateWrite(m.dir, "upload-state.json", b); err != nil {
		return errors.New("Could not save upload settings. Local files are kept.")
	}
	m.state = s
	m.status.Revision++
	m.noticeLocked() // a changed queue may have made the event notice stale
	m.cleanPrepLocked(0)
	return nil
}

const (
	unlinkedLine = "Link to relaxbro.app to upload finished raid combat logs."
	offLine      = "Uploads are off. Local combat logs are kept."
)

// statusRows is the status line's precedence, highest first: Status shows
// the first row that applies. The line itself is never stored, so it cannot
// go stale; the only stored text is the event notice (row "notice").
//
//	row       applies when                                      line
//	relink    unlinked and the transport has a relink notice    that notice
//	off       uploads are off in Settings                       offLine
//	unlinked  unlinked                                          unlinkedLine
//	quota     the quota gate is closed (uploads are on)         QuotaNotice
//	progress  a transfer is running and reported its progress   the progress
//	          under the current link (a link change clears it)
//	notice    the event notice is active (statusNotice)         its text
//	backoff   a ready active job and the worker's retry         retryLine (retrying at HH:MM), or
//	          deadline, stamped with the current link gen and   retryNowLine once the deadline
//	          enablement epoch, with the retried pass not       has passed
//	          started yet
//	queue     always                                            queueNoticeLocked
//
// Status reads the link once (statusView): the line and Status.Linked agree.

// statusView is what Status reads once per call.
type statusView struct{ linked bool }

var statusRows = []struct {
	name string
	line func(*Manager, statusView) (string, bool)
}{
	{"relink", func(m *Manager, v statusView) (string, bool) {
		if link, ok := m.transport.(interface{ LinkNotice() string }); ok && !v.linked {
			notice := link.LinkNotice()
			return notice, notice != ""
		}
		return "", false
	}},
	{"off", func(m *Manager, _ statusView) (string, bool) { return offLine, !m.enabledLocked() }},
	{"unlinked", func(m *Manager, v statusView) (string, bool) { return unlinkedLine, !v.linked }},
	// Nothing is sent until the PC is linked: unlinked outranks the quota.
	{"quota", func(m *Manager, _ statusView) (string, bool) {
		return QuotaNotice, m.enabledLocked() && m.now().Before(m.state.QuotaUntil)
	}},
	{"progress", func(m *Manager, _ statusView) (string, bool) { return m.progress, m.activeID != "" && m.progress != "" }},
	{"notice", func(m *Manager, _ statusView) (string, bool) { return m.noticeLocked() }},
	{"backoff", func(m *Manager, _ statusView) (string, bool) { return m.backoffLineLocked() }},
	{"queue", func(m *Manager, _ statusView) (string, bool) { return m.queueNoticeLocked(), true }},
}

// lineLocked derives the status line from live state and the event notice.
func (m *Manager) lineLocked(v statusView) string {
	for _, row := range statusRows {
		if line, ok := row.line(m, v); ok {
			return line
		}
	}
	return ""
}

// statusNotice is an event the queue's state does not show: a pass outcome
// (a transfer's result or failure, a refusal, a removal, a stopped job, a
// failed save) or a failed /me. There is one; a newer event replaces it.
// It is cleared, and never comes back, when:
//   - the device link generation changes (it is the old link's);
//   - the queue's own line (queueNoticeLocked) is no longer the one it was
//     recorded against: a job was added, removed, stopped, held or released,
//     or a wait ended, so the event no longer describes this queue;
//   - a later worker pass that took a job gets a /me answer (that pass
//     records its own outcome, or none);
//   - for a failed /me only: any /me (the worker's or Officer's) succeeds.
type statusNotice struct {
	seq      uint64 // the event's id: an equal later event is a new one
	text     string
	meFailed bool   // a failed /me: a successful one clears it
	gen      uint64 // the device link generation it was recorded under
	basis    string // queueNoticeLocked when it was recorded
}

// recordLocked makes text the event notice, against the queue as it is now.
func (m *Manager) recordLocked(text string, meFailed bool) {
	m.noticeSeq++
	m.notice = statusNotice{seq: m.noticeSeq, text: text, meFailed: meFailed, gen: m.transportGen(), basis: m.queueNoticeLocked()}
}

// noticeLocked is the active event notice; a stale one is cleared for good.
func (m *Manager) noticeLocked() (string, bool) {
	n := m.notice
	if n.text == "" {
		return "", false
	}
	if n.gen != m.transportGen() || n.basis != m.queueNoticeLocked() {
		m.notice = statusNotice{}
		return "", false
	}
	return n.text, true
}

// queueNoticeLocked derives a recovered notice from live state, after removals.
// RetryAfter without transfer/verification failures is the quiet-file wait.
// Neither persisted job text nor a prior /me error is a source of status truth.
func (m *Manager) queueNoticeLocked() string {
	if m.site == siteUnknown && m.serverScoring {
		// Only a job still pending is held: a stopped one is not sent at all.
		for _, j := range m.state.Jobs {
			if pendingUploadOnly(j) {
				return UploadOnlySiteHeld
			}
		}
	}
	for _, j := range m.state.Jobs {
		if j.Stopped {
			continue
		}
		if uploadOnly(j) && !m.offerLocked() {
			// Not selected until the site answers on (off removes it).
			if m.serverScoring {
				return UploadOnlySiteOff
			}
			return UploadOnlyOff
		}
		if j.Verifying {
			return "Waiting for combat log verification. The local file is kept."
		}
		if j.RetryAfter.After(m.now()) {
			if !j.RawDone && j.Failures == 0 && j.PackFailures == 0 {
				return errSourceBusy.Error()
			}
			return "Waiting to retry the combat log upload. The local file is kept."
		}
		return quietLine
	}
	if len(m.state.Jobs) > 0 {
		return "This upload has stopped; local files are kept."
	}
	return "Linked to relaxbro.app. Finished logs upload when a written night file is available."
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.linkLocked() // not the old link's role or switch after a relink
	s := m.status
	v := statusView{linked: m.transport.Linked()}
	s.Message = m.lineLocked(v)
	s.PackMessage = m.packMessageLocked()
	s.RemovedLog = m.removedLocked()
	s.Linked = v.linked
	s.Enabled = m.enabledLocked()
	s.ServerScoring = m.offerLocked()
	s.UploadOnlyNote = m.noteLocked()
	s.Pending = len(m.state.Jobs)
	return s
}
func (m *Manager) TakeNotice() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.transport.Linked() || m.state.NoticeSeen {
		return "", nil
	}
	s := m.state
	s.NoticeSeen = true
	if err := m.saveLocked(s); err != nil {
		return "", err
	}
	return NoticeText, nil
}
func (m *Manager) SetEnabled(enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.setEnabledLocked(enabled)
}

func (m *Manager) setEnabledLocked(enabled bool) error {
	if m.closed {
		return errors.New("Application is closing.")
	}
	s := m.state
	s.Enabled = &enabled
	reenabled := enabled && !m.enabledLocked()
	if enabled && !m.enabledLocked() {
		resumeJobs(&s, time.Time{})
	}
	if !enabled {
		for _, job := range m.state.Jobs {
			if job.Started && !job.Stopped {
				retireJob(&s, job)
			}
		}
	}
	if err := m.saveLocked(s); err != nil {
		return err
	}
	if reenabled {
		// A new enablement epoch: the old retry deadline no longer applies,
		// and a refusal or stopped notice from before is not this epoch's.
		m.epoch++
		m.retryAt = time.Time{}
		if strings.HasSuffix(m.notice.text, stoppedText) {
			m.notice = statusNotice{}
		}
	}
	if !enabled {
		if m.active != nil {
			m.active()
		}
		for seq, stop := range m.officerStops {
			stop()
			delete(m.officerStops, seq)
		}
		m.wakeLocked() // only pending abandon controls may run while off
	} else {
		m.wakeLocked()
	}
	return nil
}

// Wake nudges ordinary work or a successful link; it does not bypass cooldowns.
func (m *Manager) Wake() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.closed {
		m.linkLocked() // a successful relink stops active upload-only work without UI polling
		m.refreshLocked(false)
		m.wakeLocked()
	}
}
func (m *Manager) wakeLocked() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}
func (m *Manager) Enqueue(in RawInput) error { return m.enqueue(in, nil, nil) }

// enqueue is Enqueue; a non-nil grown is the job that in, a fresh score of its
// longer log, replaces, and leftOut its notices for nights not in it. If that
// job is no longer as it was, nothing changes.
func (m *Manager) enqueue(in RawInput, grown *queued, leftOut []string) error {
	if _, _, _, err := inputMetadata(in); err != nil {
		return err
	}
	if in.Found != nil && !m.ServerScoring() {
		return errors.New(UploadOnlyOff)
	}
	in.Nights = raidNightFiles(in.Nights)

	m.mu.Lock()
	defer m.mu.Unlock()
	// The excerpt is frozen before the job exists, so every retry, restart
	// or relink sends these exact bytes; failure or oversize: no prep. It is
	// frozen under m.mu so cleanPrepLocked never sees it before its job; a
	// copy this call does not keep goes at the next clean.
	if in.Prep == nil && len(in.PrepExcerpt) > 0 {
		if d, e := FreezePrep(m.dir, in.PrepExcerpt); e == nil {
			in.Prep = d
		}
	}
	in.PrepExcerpt = nil
	data, err := json.Marshal(in)
	if err != nil {
		return errors.New("Could not prepare upload queue.")
	}
	var copyInput RawInput
	_ = json.Unmarshal(data, &copyInput)
	if m.closed {
		return errors.New("Application is closing.")
	}
	if !m.transport.Linked() {
		return errors.New("Link this app before uploading.")
	}
	if !m.enabledLocked() {
		return errors.New("Uploads are off in Settings.")
	}
	if grown != nil && !m.unchangedLocked(grown) {
		return context.Canceled
	}
	defer m.cleanPacksLocked()
	officer := m.status.IsOfficer && (m.status.Role == "officer" || m.status.Role == "admin")
	if m.status.Role != "" && !officer || m.status.Role == "" && m.packBuilder != nil {
		for i := range copyInput.Nights {
			copyInput.Nights[i].PackRefs = nil
			copyInput.Nights[i].PackError = ""
			copyInput.Nights[i].PackPending = m.status.Role == "" && m.packBuilder != nil
		}
	} else {
		m.stagePacks(in, &copyInput)
		for i := range copyInput.Nights {
			n := &copyInput.Nights[i]
			if officer && m.packBuilder != nil && len(n.PackRefs) == 0 && n.PackError == "" {
				n.PackPending = true
			}
		}
	}
	next := queued{}
	if grown != nil {
		next.NightsAccepted, next.NightsDone = grown.NightsAccepted, grown.NightsDone
		owePacks(&next, *grown)
	}
	for i := range copyInput.Nights {
		if n := &copyInput.Nights[i]; carriedNight(grown, *n) {
			// A pack is bound to its night's bytes, which stay here. The one of
			// the accepted bytes goes out from PacksOwed.
			n.PackRefs, n.PackError, n.PackPending = nil, "", false
			acceptNight(&next, *n)
			next.NightsCarried = append(next.NightsCarried, nightIdentity(*n))
		}
	}
	data, _ = json.Marshal(copyInput)
	h := sha256.Sum256(data)
	id := hex.EncodeToString(h[:])
	for _, j := range m.state.Jobs {
		if j.ID == id && !j.Stopped && len(j.NightsCarried) == 0 && reflect.DeepEqual(j.Input, copyInput) {
			// Asking again tries again: a job a non-retryable failure left
			// has no timer. An ordinary wake: cooldowns still hold.
			m.wakeLocked()
			return nil
		}
	}
	// Same raw identity keeps its job and in-flight transfer. Only night work
	// changes; the original manifest inputs remain frozen across restart.
	for i, j := range m.state.Jobs {
		if !j.Stopped && j.Input.Path == copyInput.Path && sameRaw(j.Input, copyInput) && (j.Input.Found == nil) == (copyInput.Found == nil) {
			scored := copyInput.Nights
			copyInput.Nights = mergeNights(j.Input.Nights, scored)
			// The queued manifest is frozen: a later capture never adds,
			// replaces or drops its prep.
			copyInput.Prep = j.Input.Prep
			if _, _, _, err := inputMetadata(copyInput); err != nil {
				return err
			}
			s := m.state
			s.Jobs = append([]queued(nil), s.Jobs...)
			resetChangedPacks(&s.Jobs[i], copyInput)
			sendCarried(&s.Jobs[i], scored)
			s.Jobs[i].Input = copyInput
			if err := m.saveLocked(s); err != nil {
				return err
			}
			m.wakeLocked()
			return nil
		}
	}
	// Upload-only never displaces pending scored work (#163 b): a queued scored
	// job for the same unchanged log already sends this raw log, with its night
	// files. A stopped one is not pending and may be replaced as below.
	if copyInput.Found != nil {
		for _, j := range m.state.Jobs {
			if !j.Stopped && j.Input.Found == nil && j.Input.Path == copyInput.Path && sameRaw(j.Input, copyInput) {
				return errors.New(UploadOnlyScoredQueued)
			}
		}
	}
	// A newly written result supersedes older queued snapshots of this source.
	// Persist first; cancellation and completion must not discard the replacement.
	s := m.state
	s.Jobs = make([]queued, 0, len(m.state.Jobs)+1)
	cancelActive := false
	for _, j := range m.state.Jobs {
		if j.Input.Path == copyInput.Path {
			if j.Started && !j.Stopped {
				retireJob(&s, j)
			}
			cancelActive = cancelActive || j.ID == m.activeID
			continue
		}
		s.Jobs = append(s.Jobs, j)
	}
	active := 0
	for _, j := range s.Jobs {
		if !j.Stopped && !packOnly(j) {
			active++
		}
	}
	if active >= 20 {
		return errors.New("Upload queue is full. Keep the local files and retry later.")
	}
	// Night/raw work owns capacity. Evict oldest retired or pack-only
	// snapshots as needed; optional pack retries never block a new source.
	for i := 0; len(s.Jobs) >= 20 && i < len(s.Jobs); {
		if s.Jobs[i].Stopped || packOnly(s.Jobs[i]) {
			s.Jobs = append(s.Jobs[:i], s.Jobs[i+1:]...)
		} else {
			i++
		}
	}
	next.ID, next.Input = id, copyInput
	s.Jobs = append(s.Jobs, next)
	s.LeftOut = m.leftOutLocked(copyInput.Path, leftOut)
	if err = m.saveLocked(s); err != nil {
		return err
	}
	if cancelActive && m.active != nil {
		m.active()
	}
	m.wakeLocked()
	return nil
}
func (m *Manager) Start() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.started {
		return
	}
	m.started = true
	m.wg.Add(1)
	m.wakeLocked()
	go m.loop()
}
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.cancel()
	if m.active != nil {
		m.active()
	}
	m.mu.Unlock()
	m.wg.Wait()
}
func quietInput(in RawInput) error {
	_, source, _, err := inputMetadata(in)
	if err != nil {
		return err
	}
	st, err := os.Lstat(in.Path)
	if err != nil || !st.Mode().IsRegular() {
		return errSourceUnavailable
	}
	if time.Since(st.ModTime()) < QuietPeriod {
		return errSourceBusy
	}
	if st.Size() != source.Bytes {
		return errSourceChanged
	}
	return nil
}

func (m *Manager) loop() {
	defer m.wg.Done()
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	delay := m.retryBase
	// backoff retries a failed pass later: bounded, doubling, never busy.
	backoff := func() {
		timer.Reset(delay)
		m.retryAt, m.retryGen, m.retryEpoch = m.now().Add(delay), m.transportGen(), m.epoch
		m.retrySeq++
		delay *= 2
		if delay > 30*time.Minute {
			delay = 30 * time.Minute
		}
	}
	// holdBackoff is backoff for a held upload-only job (site unknown): an
	// ordinary wake does not ask /me again before the timer.
	holdBackoff := func() {
		m.heldUntil = m.now().Add(delay)
		backoff()
	}
	for {
		timed := false
		select {
		case <-m.ctx.Done():
			return
		case <-m.kick:
		case <-timer.C:
			timed = true
		}
		m.abandonPending()
		// An opt-out gates uploads and /me; only explicit retirement runs while off.
		m.mu.Lock()
		m.linkLocked() // a relink forgets the old link's answer: this pass asks /me again
		// Persisted cooldowns survive restart; ordinary wakes cannot revive early.
		if m.enabledLocked() {
			s := m.state
			if resumeJobs(&s, m.now()) {
				if e := m.saveLocked(s); e != nil {
					m.recordLocked(e.Error(), false)
				}
			}
			for _, j := range m.state.Jobs {
				if !j.RetryAfter.IsZero() {
					wait := j.RetryAfter.Sub(m.now())
					if wait > 0 && wait < time.Minute {
						timer.Reset(wait)
					} else {
						timer.Reset(time.Minute)
					}
				}
			}
		}
		// A held upload-only job (site unknown or off) needs a fresh /me to go
		// out or be removed, even with nothing else to send.
		if m.closed || !m.enabledLocked() || !m.transport.Linked() || (m.nextJobLocked() == nil && m.status.Role != "" && !m.heldUploadOnlyLocked() && !m.refreshMe) {
			m.mu.Unlock()
			continue
		}
		// A held job's backoff is a cooldown: an ordinary Wake (or a Retry
		// within MeRefreshInterval) waits for the timer; a new /me answer
		// that turns the site on or off is not held (heldUploadOnlyLocked
		// or site changes), and other queued work still goes out.
		if !timed && m.site == siteUnknown && m.heldUploadOnlyLocked() && m.nextJobLocked() == nil && m.now().Before(m.heldUntil) {
			m.mu.Unlock()
			continue
		}
		if remaining := m.state.QuotaUntil.Sub(m.now()); remaining > 0 {
			timer.Reset(remaining)
			m.mu.Unlock()
			continue
		}
		// A pass that runs only for a Wake or Retry /me refresh (nothing due,
		// the role known, no held upload-only job) learns the answer and,
		// when the /me answered, leaves the status line and the timers as
		// they were: a pending job keeps its waiting line. A failed refresh
		// takes the normal error path (message, quota gate, backoff).
		refreshOnly := m.nextJobLocked() == nil && m.status.Role != "" && !m.heldUploadOnlyLocked()
		ctx, cancel := context.WithCancel(m.ctx)
		m.active = cancel
		m.status.Busy = true
		m.status.Revision++
		m.retryAt = time.Time{} // the backoff (if any) has ended: this pass is the retry
		m.refreshMe = false
		m.progress = ""
		meSeq, meGen := m.askMeLocked()
		job := m.nextJobLocked()
		if job != nil {
			m.activeID = job.ID
			// A verifying job polls finish only with the choice its start
			// saved; without one (an older job) this pass starts once.
			ctx = context.WithValue(ctx, verificationKey{}, job.Verifying && job.StartPrep != nil)
			ctx = m.progressContext(ctx, job.ID)
		}
		m.mu.Unlock()
		identity, meErr := m.transport.Me(ctx)
		// The site's switch read now, not the answer at enqueue, decides
		// whether an upload-only job goes out; the client checks it again.
		// Answers apply in request order: an older /me finishing after a newer
		// one (Officer's) never overrides it, so the switch is the newest answer.
		// The role is the newest answer's too: the worker's own /me, when a
		// newer one (Officer's) has answered, does not decide the send.
		m.mu.Lock()
		if m.linkLocked() != meGen {
			// The link changed while this /me was out: the answer is the old
			// link's. It is not applied and decides nothing (no fallback
			// either); the pass ends below and the next asks the new link.
			identity, meErr = Identity{}, errLinkChanged
		} else if m.applyMeLocked(meSeq, identity, meErr) {
			m.learnSiteLocked(identity, meErr)
			if meErr == nil {
				m.status.Role, m.status.IsOfficer = identity.Role, identity.IsOfficer
				m.status.Revision++
			}
		} else if meErr != nil && ctx.Err() == nil {
			// The worker's own /me failed after a newer one answered: the
			// failure is not this session's answer, so the newest answer
			// (and its failure, if it failed) decides this pass. A cancelled
			// pass keeps its own error.
			identity, meErr = m.meIdentity, m.meErr
		}
		siteOn := m.offerLocked()
		member := m.memberLocked()
		m.mu.Unlock()
		ctx = context.WithValue(ctx, serverScoringKey{}, siteOn)
		err := meErr
		var nightErr, rawErr error
		// errGen, nightGen: the link generation when the request behind err
		// (nightErr) went out. Only an error from the old link is dropped
		// after a relink; the new link's refusal (a quota) is handled as usual.
		errGen, nightGen := meGen, meGen
		// Not on: the upload-only job is not sent. Only an explicit off
		// removes it (below); unknown holds it, and the status says so.
		heldUploadOnly := err == nil && job != nil && uploadOnly(*job) && !siteOn
		if heldUploadOnly {
			err = errors.New(UploadOnlySiteHeld)
		}
		// Upload-only is every guild member's while the site's switch is on:
		// the newest /me's role, not the one at enqueue, decides whether the
		// raw log goes out (#163 a); a role outside the member set is refused.
		// A scored job's raw upload is not gated here.
		refusedUploadOnly := err == nil && job != nil && uploadOnly(*job) && !member
		if refusedUploadOnly {
			err = errors.New(UploadOnlyMembersOnly)
		}
		// packErrNight is the first refusal of a night with a browse pack (refs
		// or a deferred build) that is not server_scored: decided per night, so a
		// server-scored night never hides another night's notice.
		var packErrNight error
		if err == nil && job != nil && !job.RawDone {
			err = quietInput(job.Input)
		}
		if err == nil && job != nil {
			for _, night := range job.Input.Nights {
				if ctx.Err() != nil {
					err = ctx.Err()
					break
				}
				if nightAccepted(*job, night) {
					continue
				}
				gen := m.transportGen()
				_, e := m.transport.UploadNight(ctx, night)
				if e == nil {
					e = m.updateJob(job, func(j *queued) { acceptNight(j, night) })
				}
				if quotaExceeded(e) {
					err, errGen = e, gen
					break
				}
				if e != nil && !retryable(nightErr) {
					nightErr, nightGen = e, gen
				}
				// A server-scored night keeps the site's own pack: not a failed upload.
				var refused *Refusal
				if e != nil && packErrNight == nil && (len(night.PackRefs) != 0 || night.PackPending) && !(errors.As(e, &refused) && serverScored(refused.Status, refused.Code)) {
					packErrNight = e
				}
			}
			// The site alone decides night-file permission. A member's 403 must not
			// discard a permitted raw upload or turn the local log into a cleanup target.
			// Checked again just before the raw send: a newer /me (Officer's)
			// may have answered since this pass's. Not on holds the job (off
			// removes it below); a non-member role refuses it. A /me that
			// changes either during the send stops it (stopUploadOnlyLocked).
			if err == nil && !job.RawDone && uploadOnly(*job) {
				m.mu.Lock()
				relinked := m.linkLocked() != meGen
				siteOn, member = m.offerLocked(), m.memberLocked()
				m.mu.Unlock()
				if relinked {
					err = errLinkChanged
				} else if !siteOn {
					heldUploadOnly = true
					err = errors.New(UploadOnlySiteHeld)
				} else if !member {
					refusedUploadOnly = true
					err = errors.New(UploadOnlyMembersOnly)
				}
			}
			if err == nil && !job.RawDone {
				err = m.markStarted(job)
				if err == nil {
					sendCtx := context.WithValue(context.WithValue(ctx, ownerRestartKey{}, true), serverScoringKey{}, siteOn)
					sendCtx = context.WithValue(sendCtx, linkGenKey{}, meGen)
					sendCtx = m.startPrepContext(sendCtx, job)
					errGen = m.transportGen()
					err = m.transport.UploadRaw(context.WithValue(sendCtx, uploadOnlyMemberKey{}, member), *job.RawInput)
					rawErr = err
					if err == nil {
						err = m.updateJob(job, func(j *queued) { j.RawDone = true })
					}
				}
			}
			// A temporary night failure still needs a retry after raw completion.
			// Next start skips the already-complete raw objects; a permanent night
			// refusal (notably a member's 403) does not keep the queue alive forever.
			if err == nil && retryable(nightErr) {
				err, errGen = nightErr, nightGen
			}
		}
		if packErrNight != nil && identity.IsOfficer && (identity.Role == "officer" || identity.Role == "admin") {
			m.packNotice("Browse pack not uploaded: night file: " + packErrNight.Error() + " Night and raw uploads are kept.")
		}
		var packErr error
		if meErr == nil && job != nil && !heldUploadOnly && !refusedUploadOnly && ctx.Err() == nil {
			packGen := m.transportGen()
			packErr = m.uploadPacks(ctx, job, identity)
			if errors.Is(packErr, errPackSuperseded) {
				packErr = nil
			}
			if err == nil {
				err, errGen = packErr, packGen
			}
		}
		// The log is quiet but no longer the scored size: score it again.
		if job != nil && errors.Is(err, errSourceChanged) {
			err = m.rescore(ctx, job)
		}
		cancel()
		m.mu.Lock()
		m.active = nil
		m.activeID = ""
		m.status.Busy = false
		m.status.Revision++
		m.progress = ""
		if m.closed {
			m.mu.Unlock()
			return
		}
		if !m.enabledLocked() {
			m.mu.Unlock()
			continue
		}
		currentGen := m.linkLocked()
		relinked := currentGen != meGen
		// A request may select its token after the operation started, or
		// retry under a newer link. Prefer the actual HTTP refusal's origin.
		var refusal *Refusal
		if errors.As(err, &refusal) && refusal.linkBound {
			errGen = refusal.linkGen
		}
		if relinked && err != nil && (errGen != currentGen || errors.Is(err, errLinkChanged)) {
			// The link changed during this pass and err is the old link's
			// (its /me, a request sent with its token, the relink's stop): not
			// the new link's. No failure counted, no backoff: the next pass
			// asks /me with the new link. A refusal to a request sent under
			// the new link takes the usual path below (a quota waits).
			m.wakeLocked()
			m.mu.Unlock()
			continue
		}
		if meErr == nil && meSeq == m.meApplied && !relinked {
			m.status.Role = identity.Role
			m.status.IsOfficer = identity.IsOfficer
		}
		// The event notice's pass-clear conditions (statusNotice): a full
		// pass that took a job replaces it with its own outcome (recorded
		// below, or none); a pass with no job (a refresh, or the /me a relink
		// asks for) ends only a failed /me's notice. So a send confirmed
		// under the new link's token keeps its result (hermes r8 ruling).
		if !refreshOnly && job != nil || meErr == nil && m.notice.meFailed {
			m.notice = statusNotice{}
		}
		// The answer may have changed the queue's state since the pass began:
		// an off answer with an upload-only job queued is handled below, as
		// is a job held by an unknown answer. Only an answered refresh ends
		// here: a failed one (429 quota_exceeded, a 403 refusal, an unlinked
		// token) keeps its message, QuotaUntil and backoff below.
		// An upload-only pass that did not finish is judged by the newest
		// /me, which may have stopped it: not on holds the job (off removes
		// it below), and a demotion refuses it. Neither counts as a failure.
		// This pass's failed /me (its own, or a newer failure that superseded
		// it) keeps its message and backoff.
		ownMeFailed := meErr != nil && !errors.Is(meErr, context.Canceled)
		if job != nil && uploadOnly(*job) && err != nil && !heldUploadOnly && !refusedUploadOnly && !ownMeFailed {
			if !m.offerLocked() {
				heldUploadOnly, rawErr = true, nil
				err = errors.New(UploadOnlySiteHeld)
			} else if !m.memberLocked() {
				refusedUploadOnly, rawErr = true, nil
				err = errors.New(UploadOnlyMembersOnly)
			}
		}
		// The site's newest answer is off (this pass's /me or a newer one
		// during the transfer, which stopped it): no upload-only job stays
		// queued (#157's removal, with its own notice and Score on this PC);
		// scored jobs are untouched.
		if m.site == siteOff && m.serverScoring {
			dropped, e := m.dropUploadOnlyLocked()
			if e != nil {
				// The job stays queued: show why and retry later, as other
				// failures do (no wake, so no /me loop).
				m.recordLocked(e.Error(), false)
				backoff()
				m.mu.Unlock()
				continue
			}
			if heldUploadOnly || dropped && job != nil && uploadOnly(*job) {
				m.recordLocked(UploadOnlySiteOffRemoved, false)
				if m.nextJobLocked() != nil || len(m.state.Abandon) > 0 {
					m.wakeLocked()
				}
				m.mu.Unlock()
				continue
			}
		}
		if refusedUploadOnly {
			if e := m.refuseUploadOnlyLocked(*job); e != nil {
				// The refused job stays queued: show why and retry later, as
				// other failures do (no wake, so no /me loop).
				m.recordLocked(e.Error(), false)
				backoff()
				m.mu.Unlock()
				continue
			}
			m.recordLocked(UploadOnlyMembersOnly, false)
			if m.nextJobLocked() != nil || len(m.state.Abandon) > 0 {
				m.wakeLocked()
			}
			m.mu.Unlock()
			continue
		}
		if refreshOnly && meErr == nil && job == nil && !m.heldUploadOnlyLocked() {
			// An answered refresh records nothing: the line is the queue's,
			// or an event notice still standing (statusNotice).
			if m.nextJobLocked() != nil || len(m.state.Abandon) > 0 {
				m.wakeLocked()
			}
			m.mu.Unlock()
			continue
		}
		if err == nil {
			if job != nil {
				s := m.state
				s.Jobs = make([]queued, 0, len(m.state.Jobs))
				for _, current := range m.state.Jobs {
					if current.ID != job.ID {
						s.Jobs = append(s.Jobs, current)
					} else if !sameScore(current, *job) {
						// A new score arrived during this transfer; finish its night files next.
						current.RawDone = true
						s.Jobs = append(s.Jobs, current)
					}
				}
				if e := m.saveLocked(s); e != nil {
					err = e
				} else {
					m.cleanPacksLocked()
					done := "Raw combat log uploaded and confirmed. The local file is kept."
					if job.Input.Found != nil && m.serverScoring {
						done = UploadOnlyDone
					}
					if nightErr != nil {
						done += " Night file: " + nightErr.Error()
					}
					m.recordLocked(done, false)
				}
			}
		}
		if err != nil {
			// The failure is this pass's event (a failed /me's until a /me
			// answers); each branch below records it after its own saves.
			failure := func(text string) { m.recordLocked(text, meErr != nil) }
			if job != nil && errors.Is(err, context.Canceled) && !m.queuedLocked(job.ID) {
				// A replacement superseded this transfer (Enqueue cancelled
				// it): its cancellation is not an outcome. The next pass sends
				// the replacement.
				m.wakeLocked()
				m.mu.Unlock()
				continue
			}
			failure(err.Error())
			if quotaExceeded(err) {
				s := m.state
				s.QuotaUntil = m.now().Add(QuotaBackoff)
				if e := m.saveLocked(s); e != nil {
					// Retain the in-memory gate even if persistence fails.
					m.state.QuotaUntil = s.QuotaUntil
					failure(QuotaNotice + " " + e.Error())
				}
				timer.Reset(QuotaBackoff)
				m.mu.Unlock()
				continue
			}
			if packErr != nil && err == packErr && !job.RetryAfter.IsZero() {
				timer.Reset(max(time.Millisecond, job.RetryAfter.Sub(m.now())))
				if m.nextJobLocked() != nil {
					m.wakeLocked()
				}
				m.mu.Unlock()
				continue
			}
			var waiting *verificationWait
			if job != nil && (errors.Is(err, errSourceBusy) || errors.As(err, &waiting)) {
				s := m.state
				s.Jobs = append([]queued(nil), s.Jobs...)
				wait := time.Minute
				for i := range s.Jobs {
					if s.Jobs[i].ID == job.ID {
						if waiting != nil {
							s.Jobs[i].Verifying = true
							// Saturate the counter at the capped interval.
							if s.Jobs[i].VerifyPolls < 6 {
								s.Jobs[i].VerifyPolls++
							}
							wait = recoveryDelay(s.Jobs[i].VerifyPolls) / time.Second * waiting.unit
						}
						s.Jobs[i].RetryAfter = m.now().Add(wait)
					}
				}
				timer.Reset(wait)
				if e := m.saveLocked(s); e != nil {
					failure(e.Error())
				} else {
					failure(err.Error()) // against the wait just saved
					if m.nextJobLocked() != nil {
						m.wakeLocked()
					}
				}
				m.mu.Unlock()
				continue
			}
			if job != nil && (errors.Is(err, errSourceUnavailable) || errors.Is(err, errSourceChanged) || errors.Is(err, errRescore) || rawErr != nil) {
				if m.failedJobLocked(*job, err, failure) {
					timer.Stop()
					m.wakeLocked()
					m.mu.Unlock()
					continue
				}
			}
			var r *Refusal
			// Permission/format refusals require user action. Transient failures and
			// files that are still changing retry with a bounded, non-busy backoff.
			if heldUploadOnly {
				holdBackoff()
			} else if !errors.As(err, &r) || retryable(err) {
				if ownMeFailed && m.site == siteUnknown && m.heldUploadOnlyLocked() {
					// A failed /me (offline) leaves the upload-only job held:
					// ordinary wakes wait for this backoff too.
					holdBackoff()
				} else {
					backoff()
				}
			}
		} else {
			if relinked {
				m.wakeLocked() // the next pass asks /me with the new link
			} else if meErr == nil && m.site == siteUnknown && m.heldUploadOnlyLocked() {
				// The site answered but not whether it scores: ask again later
				// (bounded, doubling); nothing else sets a timer for a held job.
				holdBackoff()
			} else {
				delay = m.retryBase
			}
			if m.nextJobLocked() != nil {
				m.wakeLocked()
			}
		}
		m.mu.Unlock()
	}
}

const quietLine = "Waiting for the combat log to be quiet for five minutes."

// stoppedText ends a refusal or stopped notice.
const stoppedText = "This upload has stopped; local files are kept."

// retryNowLine: the retry deadline has passed and the worker has not started
// the retried pass yet.
const retryNowLine = "Retrying the upload now."

// backoffLineLocked is the "backoff" row: a ready active job waits for the
// worker's retry deadline (live state, retryAt) after a failed pass. The
// deadline counts only under the link generation and enablement epoch it was
// set in; the worker clears it when it starts the retried pass. The event
// notice's basis stays queueNoticeLocked: a backoff does not make it stale.
func (m *Manager) backoffLineLocked() (string, bool) {
	if m.retryAt.IsZero() || m.retryGen != m.transportGen() || m.retryEpoch != m.epoch || m.queueNoticeLocked() != quietLine {
		return "", false
	}
	if !m.now().Before(m.retryAt) {
		return retryNowLine, true
	}
	return retryLine(m.retryAt), true
}

// retryLine says when the worker retries, in local time.
func retryLine(at time.Time) string {
	return "An upload attempt failed; retrying at " + at.Local().Format("15:04") + ". The local file is kept."
}

// queuedLocked: the job is still in the queue.
func (m *Manager) queuedLocked(id string) bool {
	for _, j := range m.state.Jobs {
		if j.ID == id {
			return true
		}
	}
	return false
}
