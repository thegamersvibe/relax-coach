package upload

import (
	"context"
	"errors"
	"log"
	"maps"
	"reflect"
	"time"
)

const packFormatMemoTTL = 24 * time.Hour

// Only a decoded start refusal permits a different manifest for this revision.
// A finish refusal may follow allocation and must never trigger format fallback.
type packFormatRefusal struct {
	error
	legacyProbe bool
}

func (r *packFormatRefusal) Unwrap() error { return r.error }
func packFormatUnavailable(err error) bool {
	var r *Refusal
	return errors.As(err, &r) && r.Code == "pack_format_unavailable"
}
func (c *Client) siteIdentity() string { return c.base }
func (m *Manager) packSite() string {
	if t, ok := m.transport.(interface{ siteIdentity() string }); ok {
		return t.siteIdentity()
	}
	return ""
}

func setPackFormat(j *queued, key string, format int) {
	j.PackFormats = maps.Clone(j.PackFormats)
	if j.PackFormats == nil {
		j.PackFormats = map[string]int{}
	}
	j.PackFormats[key] = format
}

func (m *Manager) packFormat(job *queued, n NightFile) int {
	if format := job.PackFormats[nightKey(n)]; format != 0 {
		return format
	}
	// Preserve manifests already attempted by the previous queue version.
	if job.PackFormat != 0 {
		return job.PackFormat
	}
	m.mu.Lock()
	legacy := m.now().Before(m.state.PackFormatOneUntil[m.packSite()])
	m.mu.Unlock()
	if !legacy {
		for _, r := range n.PackRefs {
			if r.Format == 2 {
				return 2
			}
		}
	}
	return 1
}

func (m *Manager) rememberPackFormatOne(job *queued, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || !m.enabledLocked() || m.activeID != job.ID {
		return context.Canceled
	}
	s := m.state
	s.Jobs = append([]queued(nil), s.Jobs...)
	for i := range s.Jobs {
		if s.Jobs[i].ID != job.ID {
			continue
		}
		if !reflect.DeepEqual(s.Jobs[i].Input, job.Input) {
			return errPackSuperseded
		}
		setPackFormat(&s.Jobs[i], key, 1)
		if site := m.packSite(); site != "" {
			s.PackFormatOneUntil = maps.Clone(s.PackFormatOneUntil)
			if s.PackFormatOneUntil == nil {
				s.PackFormatOneUntil = map[string]time.Time{}
			}
			now := m.now()
			for site, until := range s.PackFormatOneUntil {
				if !now.Before(until) {
					delete(s.PackFormatOneUntil, site)
				}
			}
			s.PackFormatOneUntil[site] = now.Add(packFormatMemoTTL)
		}
		if err := m.saveLocked(s); err != nil {
			return err
		}
		setPackFormat(job, key, 1)
		log.Print("Guild upload pack format unavailable; using format 1 for 24 hours.")
		return nil
	}
	return context.Canceled
}
