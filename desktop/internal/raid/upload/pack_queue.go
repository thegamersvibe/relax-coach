package upload

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

func nightKey(n NightFile) string { return fmt.Sprintf("%x", sha256.Sum256(n.Bytes)) }
func nightIdentity(n NightFile) string {
	var header struct{ NightID string }
	_ = json.Unmarshal(n.Bytes, &header)
	return header.NightID
}
func packOnly(j queued) bool {
	if !j.RawDone {
		return false
	}
	for _, n := range j.Input.Nights {
		if !nightAccepted(j, n) {
			return false
		}
	}
	return true
}
func nightAccepted(j queued, n NightFile) bool {
	return j.NightsAccepted[nightIdentity(n)] == nightKey(n)
}
func acceptNight(j *queued, n NightFile) {
	accepted := make(map[string]string, len(j.NightsAccepted)+1)
	for id, key := range j.NightsAccepted {
		accepted[id] = key
	}
	accepted[nightIdentity(n)] = nightKey(n)
	setAccepted(j, accepted)
}
func setAccepted(j *queued, accepted map[string]string) {
	j.NightsAccepted = accepted
	j.NightsDone = nil
	for _, key := range accepted {
		j.NightsDone = append(j.NightsDone, key)
	}
}
func packBinding(n NightFile, p PackInput, m packManifest) bool {
	var header struct {
		NightID  string `json:"nightId"`
		Revision string `json:"contentHash"`
	}
	return json.Unmarshal(n.Bytes, &header) == nil && header.NightID == p.NightID && header.Revision == m.Revision
}
func (m *Manager) stagePacks(in RawInput, copyInput *RawInput) {
	for i, n := range in.Nights {
		for _, p := range n.Packs {
			manifest, err := validatePack(p)
			if err == nil && !packBinding(n, p, manifest) {
				err = errPackInvalid
			}
			var ref PackRef
			if err == nil {
				data, e := json.Marshal(p)
				err = e
				if int64(len(data)) > packLimits.Stored {
					err = ErrPackLimit
				}
				if err == nil {
					ref = PackRef{ID: fmt.Sprintf("%x", sha256.Sum256(data)), Format: manifest.FormatVersion}
					if e = privateWrite(m.dir, "pack-"+ref.ID+".json", data); e != nil {
						err = errors.New("Could not save browse pack; night and raw uploads are kept.")
					}
				}
			}
			if err != nil {
				copyInput.Nights[i].PackError = err.Error()
			} else {
				copyInput.Nights[i].PackRefs = append(copyInput.Nights[i].PackRefs, ref)
			}
		}
	}
}
func (m *Manager) readPack(ref PackRef) (PackInput, error) {
	var p PackInput
	if !hashPattern.MatchString(ref.ID) {
		return p, errPackInvalid
	}
	path := filepath.Join(m.dir, "pack-"+ref.ID+".json")
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > packLimits.Stored {
		return p, errors.New("Saved browse pack is unavailable; score the night again.")
	}
	data, err := os.ReadFile(path)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != ref.ID || json.Unmarshal(data, &p) != nil {
		return p, errPackInvalid
	}
	return p, nil
}
func (m *Manager) updateJob(job *queued, change func(*queued)) error {
	return m.updateJobIf(job, false, change)
}
func (m *Manager) updatePackJob(job *queued, change func(*queued)) error {
	return m.updateJobIf(job, true, change)
}
func (m *Manager) updateJobIf(job *queued, currentOnly bool, change func(*queued)) error {
	return m.updatePassJob(nil, job, currentOnly, change)
}

// updatePassJob is updateJobIf for a save that belongs to one pass: when the
// pass's ctx is canceled (SetEnabled(false) cancels it under m.mu) the save is
// refused, even if the same job ID was resumed and is active again.
// This is deliberately ANY cancel of the pass, not only Off: an upload-only
// stop, Enqueue replacing the active job and Close cancel it too. The next
// pass then decides prep again and the #214 conflict retry covers a different
// answer; a dropped save is safe, a stale one is not. Do not narrow it to Off.
func (m *Manager) updatePassJob(ctx context.Context, job *queued, currentOnly bool, change func(*queued)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || !m.enabledLocked() || m.activeID != job.ID || (ctx != nil && ctx.Err() != nil) {
		return context.Canceled
	}
	s := m.state
	s.Jobs = append([]queued(nil), s.Jobs...)
	for i := range s.Jobs {
		if s.Jobs[i].ID == job.ID {
			if currentOnly && !reflect.DeepEqual(s.Jobs[i].Input, job.Input) {
				return errPackSuperseded
			}
			change(&s.Jobs[i])
			if err := m.saveLocked(s); err != nil {
				return err
			}
			change(job)
			return nil
		}
	}
	return context.Canceled
}
func (m *Manager) packNotice(text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.state
	s.PackNotice = text
	if err := m.saveLocked(s); err != nil {
		m.state.PackNotice = text
		m.status.Revision++
	}
}
func packFailureText(err error) string {
	var refusal *Refusal
	if errors.As(err, &refusal) {
		switch refusal.Code {
		case "invalid_pack":
			return "the site refused the pack manifest."
		case "pack_format_unavailable":
			return "the store does not currently accept this pack format."
		case "not_found":
			return "the pack is no longer available on the site; score the night again."
		case "forbidden":
			return "the site refused this pack; another uploader may own this revision. Its completion is not confirmed."
		case "revision_mismatch":
			return "revision mismatch: the site's night changed; score the night again."
		case "upload_conflict":
			return "a different pack already owns this night revision."
		}
	}
	return err.Error()
}
func packRetry(err error) bool {
	var r *Refusal
	return !packContentRefusal(err) && (retryable(err) || errors.As(err, &r) && (siteAuthRefusal(r) || r.Code == "object_missing"))
}

// Pack work is downstream of accepted night bytes but independent of raw success.
// No pack error may call raw retirement or remove the original queued work.
func (m *Manager) uploadPacks(ctx context.Context, job *queued, identity Identity) error {
	transport, ok := m.transport.(interface {
		UploadPack(context.Context, PackInput) error
	})
	if !ok || !identity.IsOfficer || identity.Role != "officer" && identity.Role != "admin" {
		return nil
	}
	var pending error
	var waiting []string // the owed packs to try again
	own := false         // a night's own pack is to be tried again
	for i, n := range append(slices.Clone(job.PacksOwed), job.Input.Nights...) {
		key := nightKey(n)
		// Owed: the site has this night, but its log grew since, so the pack
		// goes out as saved and cannot be rebuilt.
		owed := i < len(job.PacksOwed)
		if !owed && !nightAccepted(*job, n) || containsStringValue(job.PacksFailed, key) {
			continue
		}
		if n.PackPending {
			built, err := m.buildPackSnapshot(ctx, job, n)
			if errors.Is(err, errPackSuperseded) || errors.Is(err, context.Canceled) {
				return err
			}
			if err != nil {
				if e := m.updatePackJob(job, func(j *queued) { j.PacksFailed = append(append([]string(nil), j.PacksFailed...), key) }); e != nil {
					return e
				}
				m.packNotice("Browse pack not uploaded: " + err.Error() + " Night and raw uploads are kept.")
				continue
			}
			n = built
		}
		if len(n.PackRefs) == 0 {
			if n.PackError != "" {
				m.packNotice("Browse pack not uploaded: " + n.PackError)
			}
			continue
		}
		// The user's score can replace the night at any moment of the pass.
		// Then its owed pack is not sent, and no notice speaks of it.
		replaced := func() bool { return owed && !m.owesPack(job.ID, key) }
		for !replaced() {
			format := m.packFormat(job, n)
			if job.PackFormats[key] == 0 {
				if err := m.updatePackJob(job, func(j *queued) { setPackFormat(j, key, format) }); err != nil {
					return err
				}
			}
			var ref PackRef
			for _, r := range n.PackRefs {
				if r.Format == format {
					ref = r
					break
				}
			}
			if ref.ID == "" {
				text := n.PackError
				if text == "" {
					text = "this site does not accept the available pack format."
				}
				m.packNotice("Browse pack not uploaded: " + text)
				break
			}
			if containsStringValue(job.PacksDone, ref.ID) || containsStringValue(job.PacksFailed, key) {
				break
			}
			if !m.currentPackJob(job) {
				return errPackSuperseded
			}
			if m.packExpired(job) {
				if err := m.updatePackJob(job, func(j *queued) { j.PacksFailed = append(append([]string(nil), j.PacksFailed...), key) }); err != nil {
					return err
				}
				m.packNotice("Browse pack upload stopped after 24 hours of retries. Score the night again to retry. Night and raw uploads are kept.")
				break
			}
			p, err := m.readPack(ref)
			if err == nil {
				var manifest packManifest
				manifest, err = validatePack(p)
				if err == nil && (manifest.FormatVersion != format || !packBinding(n, p, manifest)) {
					err = errPackInvalid
				}
			}
			if replaced() {
				break // while its file was read
			}
			if err == nil {
				err = transport.UploadPack(ctx, p)
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !m.currentPackJob(job) {
				return errPackSuperseded
			}
			if replaced() {
				break
			}
			if packContentRefusal(err) && !owed && !containsStringValue(job.PackRebuilt, key) {
				if e := m.updatePackJob(job, func(j *queued) { j.PackRebuilt = append(append([]string(nil), j.PackRebuilt...), key) }); e != nil {
					return e
				}
				rebuilt, buildErr := m.buildPackSnapshot(ctx, job, n)
				if buildErr == nil {
					n = rebuilt
					continue
				}
				if errors.Is(buildErr, errPackSuperseded) || errors.Is(buildErr, context.Canceled) {
					return buildErr
				}
				err = fmt.Errorf("%s Rebuild failed: %s", packFailureText(err), buildErr)
			}
			var unavailable *packFormatRefusal
			if format == 2 && errors.As(err, &unavailable) {
				if unavailable.legacyProbe {
					if err := m.updatePackJob(job, func(j *queued) {
						setPackFormat(j, key, 1)
						j.PackLegacyProbe = append(append([]string(nil), j.PackLegacyProbe...), key)
					}); err != nil {
						return err
					}
					continue // Old schema: memoize only if format 1 actually succeeds.
				}
				if err := m.rememberPackFormatOne(job, key); err != nil {
					return err
				}
				continue // Retry this same night immediately, without a fallback notice.
			}
			if err == nil {
				if format == 1 && containsStringValue(job.PackLegacyProbe, key) {
					if err = m.rememberPackFormatOne(job, key); err != nil {
						return err
					}
				}
				if err = m.updatePackJob(job, func(j *queued) {
					j.PacksDone = append(append([]string(nil), j.PacksDone...), ref.ID)
					j.PackFailures = 0
				}); err != nil {
					return err
				}
				m.packNotice("Browse pack uploaded and confirmed.")
			} else {
				text := packFailureText(err)
				if packContentRefusal(err) {
					var r *Refusal
					_ = errors.As(err, &r)
					text = "stopped after rebuilding: " + r.Code + ". Score the night again to retry."
					if owed {
						text = "stopped: " + r.Code + ". The combat log grew since. Score the night again to retry."
					}
				}
				m.packNotice("Browse pack not uploaded: " + text + " Night and raw uploads are kept.")
				var refusal *Refusal
				legacyRefused := containsStringValue(job.PackLegacyProbe, key) && errors.As(err, &refusal)
				formatRefused := format == 1 && errors.As(err, &unavailable)
				if packRetry(err) && !legacyRefused && !formatRefused {
					pending = err
					if owed {
						waiting = append(waiting, key)
					} else {
						own = true
					}
				} else if err = m.updatePackJob(job, func(j *queued) { j.PacksFailed = append(append([]string(nil), j.PacksFailed...), key) }); err != nil {
					return err
				}
			}
			break
		}
	}
	if pending != nil {
		// The user's score can replace nights during the pass: an owed pack
		// that went with its night delays nothing.
		replaced := false
		err := m.updatePackJob(job, func(j *queued) {
			replaced = replaced || !own && !slices.ContainsFunc(j.PacksOwed, func(n NightFile) bool { return slices.Contains(waiting, nightKey(n)) })
			if replaced {
				return
			}
			if j.PackFailures < 6 {
				j.PackFailures++
			}
			now := m.now()
			if j.PackRetryStarted.IsZero() {
				j.PackRetryStarted = now
			}
			j.RetryAfter = now.Add(recoveryDelay(j.PackFailures))
			if deadline := j.PackRetryStarted.Add(packRetryLifetime); j.RetryAfter.After(deadline) {
				j.RetryAfter = deadline
			}
		})
		if err != nil || replaced {
			return err
		}
	}
	return pending
}

// Only content-addressed app-owned pack snapshots are removed. Live references,
// including stopped work, retain their bytes for restart and explicit retry.
func (m *Manager) cleanPacksLocked() {
	live := map[string]bool{}
	for _, j := range m.state.Jobs {
		for _, n := range append(slices.Clone(j.PacksOwed), j.Input.Nights...) {
			for _, r := range n.PackRefs {
				live[r.ID] = true
			}
		}
	}
	entries, _ := os.ReadDir(m.dir)
	for _, e := range entries {
		id := strings.TrimSuffix(strings.TrimPrefix(e.Name(), "pack-"), ".json")
		if e.Type().IsRegular() && e.Name() == "pack-"+id+".json" && hashPattern.MatchString(id) && !live[id] {
			_ = os.Remove(filepath.Join(m.dir, e.Name()))
		}
	}
}
