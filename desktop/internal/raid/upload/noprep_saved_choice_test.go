package upload

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The successful start's choice is stored with the job, "none" included, and
// survives a restart between the start and the verifying pass. A saved
// excerpt whose frozen copy is gone before verification is still declared
// (verification sends no object), so the site's "complete" matches.
func TestStartPrepChoiceIsSavedWithTheJob(t *testing.T) {
	for _, tc := range []struct {
		name            string
		fresh, dropCopy bool
	}{{"prep-less-row", false, false}, {"no-row", true, false}, {"no-row-copy-gone", true, true}} {
		fresh := tc.fresh
		t.Run(tc.name, func(t *testing.T) {
			c, f := newRawContract(t)
			c.backoff = time.Microsecond
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			in := rawInput(t, []byte("synthetic whole log\r\n"))
			if !fresh {
				seedSiteRow(t, c, f, in, nil, false)
				f.quietConflict = true
			}
			f.wholeFileYields = MaxParts + 5 // stays pending: the job must wait
			m, err := NewManager(c.dir, c)
			if err != nil {
				t.Fatal(err)
			}
			in.PrepExcerpt = []byte(prepFixture)
			if err = m.Enqueue(in); err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitStatus(t, m, func(Status) bool {
				m.mu.Lock()
				defer m.mu.Unlock()
				return len(m.state.Jobs) == 1 && m.state.Jobs[0].Verifying
			})
			m.Close()
			state, data := readUploadState(t, c.dir)
			j := state.Jobs[0]
			if j.StartPrep == nil || !strings.Contains(string(data), `"startPrep":{`) {
				t.Fatalf("start choice not saved: %s", data)
			}
			if fresh && (j.StartPrep.Prep == nil || *j.StartPrep.Prep != *j.Input.Prep) || !fresh && j.StartPrep.Prep != nil {
				t.Fatalf("saved choice %+v for job prep %+v (row prep %t)", j.StartPrep.Prep, j.Input.Prep, fresh)
			}
			if tc.dropCopy {
				if err := os.Remove(filepath.Join(c.dir, prepDir, j.Input.Prep.SHA256+".gz")); err != nil {
					t.Fatal(err)
				}
			}
			// Restart; let verification finish.
			f.mu.Lock()
			f.wholeFileYields = 0
			starts := f.starts
			f.mu.Unlock()
			c2, err := NewClient(f.url, c.dir)
			if err != nil {
				t.Fatal(err)
			}
			c2.backoff = time.Microsecond
			m2, err := NewManager(c.dir, c2)
			if err != nil {
				t.Fatal(err)
			}
			defer m2.Close()
			m2.mu.Lock()
			s := m2.state
			s.Jobs = append([]queued(nil), s.Jobs...)
			s.Jobs[0].RetryAfter = time.Time{}
			err = m2.saveLocked(s)
			m2.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			m2.Start()
			want := (*PrepDescriptor)(nil)
			if fresh {
				want = j.Input.Prep
			}
			checkCompleted(t, m2, c2, f, f.manifest.RawHash, want)
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.starts != starts {
				t.Fatalf("the verifying pass re-started the upload (%d -> %d starts)", starts, f.starts)
			}
		})
	}
}
