package upload

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
)

// rescoreLine is the status row "progress" while a grown log is scored again.
const rescoreLine = "The combat log grew after it was scored. Scoring it again before uploading."

// ErrSourceChanged is the scorer's answer when what it scored is another log.
var ErrSourceChanged = errSourceChanged

var errRescore = errors.New("The combat log grew after it was scored and could not be scored again:")

// SetRescorer supplies the scorer for a queued log that grew after it was
// scored. The callback reads the log again and returns the whole new input for
// the same path, with a notice for each night left out of it; it queues
// nothing itself. The path may hold another file by then: the callback checks
// the bytes it scored and answers ErrSourceChanged.
func (m *Manager) SetRescorer(score func(context.Context, RawInput) (RawInput, []string, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rescorer = score
}

// rescore replaces the active job, whose log is quiet again but no longer has
// the scored size, by a fresh score of the same log. It returns
// context.Canceled once the replacement is queued: this pass is superseded, as
// by any newer score. errSourceBusy: the log is written to again, so the job
// waits as before. Any other error stops the job with a recovery delay.
func (m *Manager) rescore(ctx context.Context, job *queued) error {
	m.mu.Lock()
	score := m.rescorer
	m.mu.Unlock()
	if score == nil {
		return errSourceChanged
	}
	if err := grownLog(ctx, job.Input); err != nil {
		return err
	}
	m.mu.Lock()
	if m.activeID == job.ID {
		m.progress = rescoreLine
		m.status.Revision++
	}
	m.mu.Unlock()
	next, leftOut, err := score(ctx, job.Input)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil && next.Path != job.Input.Path {
		err = errSourceChanged
	}
	if err == nil {
		// Longer again, with or without a new modification time: wait.
		if err = quietInput(next); errors.Is(err, errSourceChanged) {
			err = errSourceBusy
		}
	}
	if err == nil {
		err = m.enqueue(next, job, leftOut)
	}
	if err == nil || errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, errSourceBusy) || errors.Is(err, errSourceUnavailable) || errors.Is(err, errSourceChanged) {
		return err
	}
	return fmt.Errorf("%w %w", errRescore, err)
}

// grownLog checks that the log still begins with exactly the bytes that were
// scored: the same log with more in it. Another or a shortened log is
// errSourceChanged.
func grownLog(ctx context.Context, in RawInput) error {
	_, source, _, err := inputMetadata(in)
	if err != nil {
		return err
	}
	f, err := os.Open(in.Path)
	if err != nil {
		return errSourceUnavailable
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, contextReader{ctx, io.LimitReader(f, source.Bytes)})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return errSourceUnavailable
	}
	if hex.EncodeToString(h.Sum(nil)) != source.SHA256 {
		return errSourceChanged
	}
	return nil
}

// carriedNight: the site already accepted this night (the same boss fights)
// from the shorter log. The new night file differs at least in the log's
// digest, so sending it would replace the stored night; it is not sent again.
// A night an earlier new score left out of the job is still known by its id.
func carriedNight(old *queued, n NightFile) bool {
	if old == nil {
		return false
	}
	for _, o := range old.Input.Nights {
		if nightIdentity(o) == nightIdentity(n) {
			return nightAccepted(*old, o)
		}
	}
	return old.NightsAccepted[nightIdentity(n)] != ""
}

// owePacks gives next, a new score of grown's longer log, the accepted nights of
// grown whose saved pack has neither arrived nor been given up. The site still
// has those nights, so their packs still fit. Only what binds a pack to its
// night is kept of the night's bytes. A pack already tried keeps its format: the
// site may hold a part of it.
func owePacks(next *queued, grown queued) {
	add := func(n NightFile) {
		key := nightKey(n)
		done := func(r PackRef) bool { return slices.Contains(grown.PacksDone, r.ID) }
		if len(n.PackRefs) == 0 || slices.ContainsFunc(n.PackRefs, done) || slices.Contains(grown.PacksFailed, key) {
			return
		}
		var header struct {
			NightID  string `json:"nightId"`
			Revision string `json:"contentHash"`
		}
		_ = json.Unmarshal(n.Bytes, &header)
		b, _ := json.Marshal(header)
		owed := NightFile{Name: n.Name, Bytes: b, PackRefs: n.PackRefs, PackError: n.PackError}
		next.PacksOwed = append(next.PacksOwed, owed)
		if format := cmp.Or(grown.PackFormats[key], grown.PackFormat); format != 0 {
			setPackFormat(next, nightKey(owed), format)
		}
		if slices.Contains(grown.PackLegacyProbe, key) {
			next.PackLegacyProbe = append(next.PackLegacyProbe, nightKey(owed))
		}
	}
	for _, n := range grown.PacksOwed {
		add(n)
	}
	for _, n := range grown.Input.Nights {
		if nightAccepted(grown, n) {
			add(n)
		}
	}
}

// owesPack: the queued job still owes the pack of this night. The user's own
// score can replace the night during the pass.
func (m *Manager) owesPack(id, key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.state.Jobs {
		if j.ID == id {
			return slices.ContainsFunc(j.PacksOwed, func(n NightFile) bool { return nightKey(n) == key })
		}
	}
	return false
}

// sendCarried: the user scored these nights again, so the ones only carried
// over from the shorter log go out after all, each before its pack. A pack still
// owed for the night they replace would no longer fit.
func sendCarried(j *queued, scored []NightFile) {
	var owed []NightFile
	for _, o := range j.PacksOwed {
		if !slices.ContainsFunc(scored, func(n NightFile) bool { return nightIdentity(n) == nightIdentity(o) }) {
			owed = append(owed, o)
		}
	}
	if len(owed) != len(j.PacksOwed) {
		j.PacksOwed = owed
		// The replacing nights do not wait for the old pack's retry.
		if j.PackFailures != 0 {
			j.RetryAfter = time.Time{}
		}
		j.PackFailures, j.PackRetryStarted = 0, time.Time{}
	}
	accepted := maps.Clone(j.NightsAccepted)
	var carried []string
	for _, id := range j.NightsCarried {
		if slices.ContainsFunc(scored, func(n NightFile) bool { return nightIdentity(n) == id }) {
			delete(accepted, id)
		} else {
			carried = append(carried, id)
		}
	}
	if len(carried) != len(j.NightsCarried) {
		j.NightsCarried = carried
		setAccepted(j, accepted)
	}
}

// sameScore: no score by the user has joined the job since this copy of it. One
// with the same bytes shows only in the carried nights it sends.
func sameScore(a, b queued) bool {
	return len(a.NightsCarried) == len(b.NightsCarried) && reflect.DeepEqual(a.Input, b.Input)
}

// leftOutLog names the nights an automatic new score left out of its log's
// upload. Nobody saw that score's page, so Status shows it for leftOutFor, or
// until the log is scored again.
type leftOutLog struct {
	Path, Text string
	At         time.Time
}

const leftOutFor = 7 * 24 * time.Hour

// leftOutLocked is the saved notices after a new score of path.
func (m *Manager) leftOutLocked(path string, notices []string) []leftOutLog {
	var out []leftOutLog
	for _, l := range m.state.LeftOut {
		if l.Path != path && m.now().Sub(l.At) < leftOutFor {
			out = append(out, l)
		}
	}
	if len(notices) > 0 {
		out = append(out, leftOutLog{path, filepath.Base(path) + " was scored again before its upload. " + strings.Join(notices, "; ") + ".", m.now()})
	}
	return out
}

// packMessageLocked is the notice line under the status: the nights left out,
// then the pack or removal notice.
func (m *Manager) packMessageLocked() string {
	var lines []string
	for _, l := range m.state.LeftOut {
		if m.now().Sub(l.At) < leftOutFor {
			lines = append(lines, l.Text)
		}
	}
	if m.state.PackNotice != "" {
		lines = append(lines, m.state.PackNotice)
	}
	return strings.Join(lines, " ")
}

// unchangedLocked: the job is still queued, active and as this pass took it.
func (m *Manager) unchangedLocked(job *queued) bool {
	for _, j := range m.state.Jobs {
		if j.ID == job.ID {
			return m.activeID == j.ID && !j.Stopped && sameScore(j, *job)
		}
	}
	return false
}
