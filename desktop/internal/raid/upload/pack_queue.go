package upload

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func nightKey(n NightFile) string { return fmt.Sprintf("%x", sha256.Sum256(n.Bytes)) }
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
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || !m.enabledLocked() || m.activeID != job.ID {
		return context.Canceled
	}
	s := m.state
	s.Jobs = append([]queued(nil), s.Jobs...)
	for i := range s.Jobs {
		if s.Jobs[i].ID == job.ID {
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
			return "the site requires officer permission for this pack."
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
	return retryable(err) || errors.As(err, &r) && (siteAuthRefusal(r) || r.Code == "object_missing" || partMismatch(r.Code))
}

// Pack work is downstream of accepted night bytes but independent of raw success.
// No pack error may call raw retirement or remove the original queued work.
func (m *Manager) uploadPacks(ctx context.Context, job *queued, identity Identity) error {
	transport, ok := m.transport.(interface {
		UploadPack(context.Context, PackInput) error
	})
	if !ok {
		return nil
	}
	var pending error
	for _, n := range job.Input.Nights {
		if len(n.PackRefs) == 0 {
			if n.PackError != "" {
				m.packNotice("Browse pack not uploaded: " + n.PackError)
			}
			continue
		}
		key := nightKey(n)
		if !containsStringValue(job.NightsDone, key) {
			m.packNotice("Browse pack not uploaded: the site must accept the night file first. Night and raw uploads are kept.")
			continue
		}
		if !identity.IsOfficer || identity.Role != "officer" && identity.Role != "admin" {
			m.packNotice("Browse pack not uploaded: only a linked officer can upload browse packs. Night and raw uploads are kept.")
			continue
		}
		for {
			format := m.packFormat(job, n)
			if job.PackFormats[key] == 0 {
				if err := m.updateJob(job, func(j *queued) { setPackFormat(j, key, format) }); err != nil {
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
			if containsStringValue(job.PacksDone, ref.ID) {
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
			if err == nil {
				err = transport.UploadPack(ctx, p)
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var unavailable *packFormatRefusal
			if format == 2 && errors.As(err, &unavailable) {
				if err := m.rememberPackFormatOne(job, key); err != nil {
					return err
				}
				continue // Retry this same night immediately, without a fallback notice.
			}
			if err == nil {
				if err = m.updateJob(job, func(j *queued) {
					j.PacksDone = append(append([]string(nil), j.PacksDone...), ref.ID)
					j.PackFailures = 0
				}); err != nil {
					return err
				}
				m.packNotice("Browse pack uploaded and confirmed.")
			} else {
				m.packNotice("Browse pack not uploaded: " + packFailureText(err) + " Night and raw uploads are kept.")
				if packRetry(err) {
					pending = err
				} else if err = m.updateJob(job, func(j *queued) { j.PacksDone = append(append([]string(nil), j.PacksDone...), ref.ID) }); err != nil {
					return err
				}
			}
			break
		}
	}
	if pending != nil {
		err := m.updateJob(job, func(j *queued) {
			if j.PackFailures < 6 {
				j.PackFailures++
			}
			j.RetryAfter = m.now().Add(recoveryDelay(j.PackFailures))
		})
		if err != nil {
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
		for _, n := range j.Input.Nights {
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
