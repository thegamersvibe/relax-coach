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
	PackMessage    string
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
}
type uploadState struct {
	PackFormatOneUntil map[string]time.Time `json:"packFormatOneUntil,omitempty"`
	PackNotice         string               `json:"packNotice,omitempty"`
	Enabled            *bool                `json:"enabled,omitempty"`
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
	status          Status
	messageRevision uint64 // status-line ownership, independent of identity/queue revisions
	lineRevision    uint64 // messageRevision the worker last settled (settleLineLocked)
	lineBasis       string // queue notice the settled line was left against
	ctx             context.Context
	cancel          context.CancelFunc
	active          context.CancelFunc
	activeID        string
	kick            chan struct{}
	started, closed bool
	wg              sync.WaitGroup
	now             func() time.Time
	packBuilder     func(context.Context, RawInput, NightFile) ([]PackInput, error)
	serverScoring   bool          // build switch (ServerScoringLive or a test override)
	site            siteSwitch    // the site's switch as this session's latest /me answered it
	removed         removedLog    // the removed upload-only job's log, this session only
	retryBase       time.Duration // first backoff delay (a minute; tests shorten it)
	meAsked         uint64        // /me requests started (worker and Officer), in order
	meApplied       uint64        // the latest request whose answer was applied
	refreshMe       bool          // Wake or Retry asked for a fresh /me with nothing queued
	lastMe          time.Time     // when the latest /me was asked
	lastRetryMe     time.Time     // when Retry last asked for a fresh /me
	heldUntil       time.Time     // a held upload-only job's /me backoff: ordinary wakes wait for it
	meIdentity      Identity      // the newest applied /me answer (worker or Officer)
	meErr           error         // the newest applied /me's failure, if it failed
	meGen           uint64        // the device link the applied answer belongs to (linkLocked)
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
	m.messageLocked(unlinkedLine)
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
	return nil
}

// messageLocked gives each status writer its own ownership, even for equal text.
// Identity, queue persistence and Busy revisions do not transfer that ownership.
func (m *Manager) messageLocked(text string) {
	m.status.Message = text
	m.messageRevision++
}

const unlinkedLine = "Link to relaxbro.app to upload finished raid combat logs."

// settleLineLocked ends every worker wake, on every exit path, so the line is
// a function of live state when the worker leaves it. It keeps the line this
// wake wrote (messageRevision moved past own), a newer writer's line (owned),
// or, on an exit that writes nothing of its own (mayKeep), the line the worker
// last settled while the queue notice it was left against is unchanged.
// Otherwise it writes the current queue's notice.
func (m *Manager) settleLineLocked(own uint64, owned, mayKeep bool) {
	notice := m.queueNoticeLocked()
	if !m.transport.Linked() {
		notice = unlinkedLine // nothing in the queue moves until this PC is linked
	}
	switch {
	case m.messageRevision != own, owned:
	case mayKeep && m.messageRevision == m.lineRevision && notice == m.lineBasis:
	default:
		m.messageLocked(notice)
	}
	m.lineRevision, m.lineBasis = m.messageRevision, notice
}

// queueNoticeLocked derives a recovered notice from live state, after removals.
// RetryAfter without transfer/verification failures is the quiet-file wait.
// Neither persisted job text nor a prior /me error is a source of status truth.
func (m *Manager) queueNoticeLocked() string {
	if m.site == siteUnknown && m.heldUploadOnlyLocked() {
		return UploadOnlySiteHeld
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
		return "Waiting for the combat log to be quiet for five minutes."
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
	if !m.enabledLocked() {
		// Settings owns this overlay, not the underlying queue/session notice.
		// An unlinked transport's notice below retains its existing precedence.
		s.Message = "Uploads are off. Local combat logs are kept."
	}
	s.PackMessage = m.state.PackNotice
	s.RemovedLog = m.removedLocked()
	s.Linked = m.transport.Linked()
	if !s.Linked {
		if link, ok := m.transport.(interface{ LinkNotice() string }); ok {
			if notice := link.LinkNotice(); notice != "" {
				s.Message = notice
			}
		}
	}
	s.Enabled = m.enabledLocked()
	s.ServerScoring = m.offerLocked()
	s.UploadOnlyNote = m.noteLocked()
	s.Pending = len(m.state.Jobs)
	if s.Enabled && m.now().Before(m.state.QuotaUntil) {
		s.Message = QuotaNotice
	}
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
	if m.closed {
		return errors.New("Application is closing.")
	}
	s := m.state
	s.Enabled = &enabled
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
	if !enabled {
		if m.active != nil {
			m.active()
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
func (m *Manager) Enqueue(in RawInput) error {
	if _, _, _, err := inputMetadata(in); err != nil {
		return err
	}
	if in.Found != nil && !m.ServerScoring() {
		return errors.New(UploadOnlyOff)
	}
	in.Nights = raidNightFiles(in.Nights)
	data, err := json.Marshal(in)
	if err != nil {
		return errors.New("Could not prepare upload queue.")
	}
	var copyInput RawInput
	_ = json.Unmarshal(data, &copyInput)

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("Application is closing.")
	}
	if !m.transport.Linked() {
		return errors.New("Link this app before uploading.")
	}
	if !m.enabledLocked() {
		return errors.New("Uploads are off in Settings.")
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
	data, _ = json.Marshal(copyInput)
	h := sha256.Sum256(data)
	id := hex.EncodeToString(h[:])
	for _, j := range m.state.Jobs {
		if j.ID == id && !j.Stopped && reflect.DeepEqual(j.Input, copyInput) {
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
			copyInput.Nights = mergeNights(j.Input.Nights, copyInput.Nights)
			if _, _, _, err := inputMetadata(copyInput); err != nil {
				return err
			}
			s := m.state
			s.Jobs = append([]queued(nil), s.Jobs...)
			resetChangedPacks(&s.Jobs[i], copyInput)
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
	s.Jobs = append(s.Jobs, queued{ID: id, Input: copyInput})
	if err = m.saveLocked(s); err != nil {
		return err
	}
	if cancelActive && m.active != nil {
		m.active()
	}
	m.messageLocked("Waiting for the combat log to be quiet for five minutes.")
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
	// A refresh failure temporarily replaces the queue's status, not its work.
	var refreshFailure uint64
	// backoff retries a failed pass later: bounded, doubling, never busy.
	backoff := func() {
		timer.Reset(delay)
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
		// Every exit of this wake settles the line (settleLineLocked). own:
		// writes after it are this wake's; passMessage: the line as the pass
		// found it; owned: a writer newer than the last /me failure owns the
		// line, unless it raced a pass that then removed jobs.
		own, passMessage, queueChanged := m.messageRevision, m.messageRevision, false
		owned := func() bool {
			return refreshFailure != 0 && m.messageRevision != refreshFailure && (!queueChanged || m.messageRevision == passMessage)
		}
		m.linkLocked() // a relink forgets the old link's answer: this pass asks /me again
		// Persisted cooldowns survive restart; ordinary wakes cannot revive early.
		if m.enabledLocked() {
			s := m.state
			if resumeJobs(&s, m.now()) {
				if e := m.saveLocked(s); e != nil {
					m.messageLocked(e.Error())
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
			m.settleLineLocked(own, owned(), true)
			m.mu.Unlock()
			continue
		}
		// A held job's backoff is a cooldown: an ordinary Wake (or a Retry
		// within MeRefreshInterval) waits for the timer; a new /me answer
		// that turns the site on or off is not held (heldUploadOnlyLocked
		// or site changes), and other queued work still goes out.
		if !timed && m.site == siteUnknown && m.heldUploadOnlyLocked() && m.nextJobLocked() == nil && m.now().Before(m.heldUntil) {
			m.settleLineLocked(own, owned(), true)
			m.mu.Unlock()
			continue
		}
		if remaining := m.state.QuotaUntil.Sub(m.now()); remaining > 0 {
			timer.Reset(remaining)
			m.settleLineLocked(own, owned(), true)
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
		m.refreshMe = false
		passMessage = m.messageRevision
		meSeq, meGen := m.askMeLocked()
		job := m.nextJobLocked()
		if job != nil {
			m.activeID = job.ID
			ctx = context.WithValue(ctx, verificationKey{}, job.Verifying)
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
		officer := m.officerLocked()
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
		// Upload-only is an officer action: the newest /me's role, not the one
		// at enqueue, decides whether the raw log goes out (#163 a). A scored
		// job's raw upload is every member's and is not gated here.
		refusedUploadOnly := err == nil && job != nil && uploadOnly(*job) && !officer
		if refusedUploadOnly {
			err = errors.New(UploadOnlyOfficersOnly)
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
			// removes it below); a demotion refuses it. A /me that changes
			// either during the send stops it (stopUploadOnlyLocked).
			if err == nil && !job.RawDone && uploadOnly(*job) {
				m.mu.Lock()
				relinked := m.linkLocked() != meGen
				siteOn, officer = m.offerLocked(), m.officerLocked()
				m.mu.Unlock()
				if relinked {
					err = errLinkChanged
				} else if !siteOn {
					heldUploadOnly = true
					err = errors.New(UploadOnlySiteHeld)
				} else if !officer {
					refusedUploadOnly = true
					err = errors.New(UploadOnlyOfficersOnly)
				}
			}
			if err == nil && !job.RawDone {
				err = m.markStarted(job)
				if err == nil {
					sendCtx := context.WithValue(context.WithValue(ctx, ownerRestartKey{}, true), serverScoringKey{}, siteOn)
					sendCtx = context.WithValue(sendCtx, linkGenKey{}, meGen)
					errGen = m.transportGen()
					err = m.transport.UploadRaw(context.WithValue(sendCtx, uploadOnlyOfficerKey{}, officer), *job.RawInput)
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
		cancel()
		m.mu.Lock()
		m.active = nil
		m.activeID = ""
		m.status.Busy = false
		m.status.Revision++
		own = m.messageRevision // a write during the transfer raced this pass
		if m.closed {
			m.settleLineLocked(own, owned(), true)
			m.mu.Unlock()
			return
		}
		if !m.enabledLocked() {
			m.settleLineLocked(own, owned(), true)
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
			m.settleLineLocked(own, owned(), true)
			m.mu.Unlock()
			continue
		}
		if meErr == nil && meSeq == m.meApplied && !relinked {
			m.status.Role = identity.Role
			m.status.IsOfficer = identity.IsOfficer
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
			} else if !m.officerLocked() {
				refusedUploadOnly, rawErr = true, nil
				err = errors.New(UploadOnlyOfficersOnly)
			}
		}
		// The site's newest answer is off (this pass's /me or a newer one
		// during the transfer, which stopped it): no upload-only job stays
		// queued (#157's removal, with its own notice and Score on this PC);
		// scored jobs are untouched.
		if m.site == siteOff && m.serverScoring {
			dropped, e := m.dropUploadOnlyLocked()
			queueChanged = dropped
			if e != nil {
				// The job stays queued: show why and retry later, as other
				// failures do (no wake, so no /me loop).
				m.messageLocked(e.Error())
				backoff()
				m.settleLineLocked(own, owned(), false)
				m.mu.Unlock()
				continue
			}
			if heldUploadOnly || dropped && job != nil && uploadOnly(*job) {
				m.messageLocked(UploadOnlySiteOffRemoved)
				if m.nextJobLocked() != nil || len(m.state.Abandon) > 0 {
					m.wakeLocked()
				}
				m.settleLineLocked(own, owned(), false)
				m.mu.Unlock()
				continue
			}
		}
		if refusedUploadOnly {
			if e := m.refuseUploadOnlyLocked(*job); e != nil {
				// The refused job stays queued: show why and retry later, as
				// other failures do (no wake, so no /me loop).
				m.messageLocked(e.Error())
				backoff()
				m.settleLineLocked(own, owned(), false)
				m.mu.Unlock()
				continue
			}
			m.messageLocked(UploadOnlyOfficersOnly)
			if m.nextJobLocked() != nil || len(m.state.Abandon) > 0 {
				m.wakeLocked()
			}
			m.settleLineLocked(own, owned(), false)
			m.mu.Unlock()
			continue
		}
		// Recover only after the newest site's hold/removal decisions. Every
		// /me failure owns its line, even when a job was selected. Never save
		// text to restore: errors and job notices can outlive their queue state.
		// A removal makes the line a function of the queue left: only a writer
		// newer than the failure and older than this pass keeps it (a write
		// that raced this pass may describe a job the pass removed).
		recovered := meErr == nil && refreshFailure != 0
		preserveNotice := recovered && owned()
		if meErr == nil {
			refreshFailure = 0
		}
		if refreshOnly && meErr == nil && job == nil && !m.heldUploadOnlyLocked() {
			// A recovered failure's line goes; otherwise the line stays only
			// while the queue it was left against is unchanged.
			if m.nextJobLocked() != nil || len(m.state.Abandon) > 0 {
				m.wakeLocked()
			}
			m.settleLineLocked(own, preserveNotice, !recovered)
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
					} else if !reflect.DeepEqual(current.Input, job.Input) {
						// A new score arrived during this transfer; finish its night files next.
						current.RawDone = true
						s.Jobs = append(s.Jobs, current)
					}
				}
				if e := m.saveLocked(s); e != nil {
					err = e
				} else {
					m.cleanPacksLocked()
					m.messageLocked("Raw combat log uploaded and confirmed. The local file is kept.")
					if job.Input.Found != nil && m.serverScoring {
						m.messageLocked(UploadOnlyDone)
					}
					if nightErr != nil {
						m.messageLocked(m.status.Message + " Night file: " + nightErr.Error())
					}
				}
			}
		}
		if err != nil {
			m.messageLocked(err.Error())
			if meErr != nil {
				refreshFailure = m.messageRevision
			}
			if quotaExceeded(err) {
				s := m.state
				s.QuotaUntil = m.now().Add(QuotaBackoff)
				if e := m.saveLocked(s); e != nil {
					// Retain the in-memory gate even if persistence fails.
					m.state.QuotaUntil = s.QuotaUntil
					m.messageLocked(QuotaNotice + " " + e.Error())
					if meErr != nil {
						refreshFailure = m.messageRevision
					}
				}
				timer.Reset(QuotaBackoff)
				m.settleLineLocked(own, preserveNotice, false)
				m.mu.Unlock()
				continue
			}
			if packErr != nil && err == packErr && !job.RetryAfter.IsZero() {
				timer.Reset(max(time.Millisecond, job.RetryAfter.Sub(m.now())))
				if m.nextJobLocked() != nil {
					m.wakeLocked()
				}
				m.settleLineLocked(own, preserveNotice, false)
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
					m.messageLocked(e.Error())
				} else if m.nextJobLocked() != nil {
					m.wakeLocked()
				}
				m.settleLineLocked(own, preserveNotice, false)
				m.mu.Unlock()
				continue
			}
			if job != nil && (errors.Is(err, errSourceUnavailable) || errors.Is(err, errSourceChanged) || rawErr != nil) {
				if m.failedJobLocked(*job, err) {
					timer.Stop()
					m.wakeLocked()
					m.settleLineLocked(own, preserveNotice, false)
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
		m.settleLineLocked(own, preserveNotice, false)
		m.mu.Unlock()
	}
}
