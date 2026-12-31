package upload

import (
	"context"
	"errors"
	"reflect"
	"time"
)

const packRetryLifetime = 24 * time.Hour

var errPackSuperseded = errors.New("browse pack superseded by a newer score")

// SetPackBuilder supplies the scorer boundary for deferred builds and one
// content-rejection rebuild. The callback must reproduce the exact night bytes.
func (m *Manager) SetPackBuilder(build func(context.Context, RawInput, NightFile) ([]PackInput, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.packBuilder = build
}

// Retain checkpoints only for unchanged snapshots, not a history of every
// earlier revision. This also makes a failed A -> B -> A re-score a fresh pack.
func resetChangedPacks(j *queued, next RawInput) {
	if reflect.DeepEqual(j.Input.Nights, next.Nights) {
		return
	}
	keys, refs := map[string]bool{}, map[string]bool{}
	for _, old := range j.Input.Nights {
		for _, n := range next.Nights {
			if nightIdentity(old) == nightIdentity(n) && nightKey(old) == nightKey(n) && reflect.DeepEqual(old.PackRefs, n.PackRefs) {
				keys[nightKey(n)] = true
				for _, ref := range n.PackRefs {
					refs[ref.ID] = true
				}
			}
		}
	}
	for _, n := range j.PacksOwed {
		keys[nightKey(n)] = true
		for _, ref := range n.PackRefs {
			refs[ref.ID] = true
		}
	}
	keep := func(values []string, allowed map[string]bool) []string {
		var out []string
		for _, value := range values {
			if allowed[value] {
				out = append(out, value)
			}
		}
		return out
	}
	j.PacksDone = keep(j.PacksDone, refs)
	j.PacksFailed = keep(j.PacksFailed, keys)
	j.PackRebuilt = keep(j.PackRebuilt, keys)
	j.PackLegacyProbe = keep(j.PackLegacyProbe, keys)
	formats := map[string]int{}
	for key, format := range j.PackFormats {
		if keys[key] {
			formats[key] = format
		}
	}
	j.PackFormats, j.PackFormat = formats, 0
	if j.PackFailures != 0 {
		j.RetryAfter = time.Time{}
	}
	j.PackFailures, j.PackRetryStarted = 0, time.Time{}
}

func packContentRefusal(err error) bool {
	var r *Refusal
	return errors.As(err, &r) && partMismatch(r.Code)
}

func (m *Manager) packExpired(job *queued) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !job.PackRetryStarted.IsZero() && !m.now().Before(job.PackRetryStarted.Add(packRetryLifetime))
}

func (m *Manager) currentPackJob(job *queued) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.state.Jobs {
		if j.ID == job.ID {
			return reflect.DeepEqual(j.Input, job.Input)
		}
	}
	return false
}

func (m *Manager) buildPackSnapshot(ctx context.Context, job *queued, night NightFile) (NightFile, error) {
	m.mu.Lock()
	build := m.packBuilder
	m.mu.Unlock()
	if build == nil {
		return night, errors.New("the pack cannot be rebuilt in this session; score the night again.")
	}
	packs, err := build(ctx, job.Input, night)
	if err != nil {
		return night, err
	}
	if ctx.Err() != nil {
		return night, ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || !m.enabledLocked() || m.activeID != job.ID {
		return night, context.Canceled
	}
	s := m.state
	s.Jobs = append([]queued(nil), s.Jobs...)
	for i := range s.Jobs {
		if s.Jobs[i].ID != job.ID {
			continue
		}
		if !reflect.DeepEqual(s.Jobs[i].Input, job.Input) {
			return night, errPackSuperseded
		}
		next := night
		next.Packs, next.PackRefs, next.PackError = nil, nil, ""
		next.PackPending = false
		in := RawInput{Nights: []NightFile{next}}
		next.Packs = packs
		m.stagePacks(RawInput{Nights: []NightFile{next}}, &in)
		next = in.Nights[0]
		if len(next.PackRefs) == 0 {
			if next.PackError != "" {
				return night, errors.New(next.PackError)
			}
			return night, errors.New("no pack could be built for the accepted night; score it again.")
		}
		replace := func(j *queued) {
			j.Input.Nights = append([]NightFile(nil), j.Input.Nights...)
			for k, n := range j.Input.Nights {
				if nightKey(n) == nightKey(night) {
					j.Input.Nights[k] = next
				}
			}
		}
		replace(&s.Jobs[i])
		if err = m.saveLocked(s); err != nil {
			return night, err
		}
		replace(job)
		return next, nil
	}
	return night, errPackSuperseded
}
