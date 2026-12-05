package upload

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAbandonedRawRecoversAfterOwnerAction(t *testing.T) {
	for _, action := range []string{"off-on", "rescore-after-reopen", "retry-after-reopen"} {
		t.Run(action, func(t *testing.T) {
			m, c, f, in, release := heldRawUpload(t)
			f.interrupt = 0
			if err := m.SetEnabled(false); err != nil {
				t.Fatal(err)
			}
			release()
			waitAbandoned(t, f)
			waitStatus(t, m, func(s Status) bool { return !s.Busy })
			if action != "off-on" {
				m.Close()
				fresh, err := NewClient(c.base, c.dir)
				if err != nil {
					t.Fatal(err)
				}
				m, err = NewManager(c.dir, fresh)
				if err != nil {
					t.Fatal(err)
				}
				defer m.Close()
			}
			if err := m.SetEnabled(true); err != nil {
				t.Fatal(err)
			}
			if action == "rescore-after-reopen" {
				if err := m.Enqueue(in); err != nil {
					t.Fatal(err)
				}
			}
			if action == "retry-after-reopen" {
				retry, ok := any(m).(interface{ Retry() error })
				if !ok {
					t.Fatal("no owner retry operation")
				}
				if err := retry.Retry(); err != nil {
					t.Fatal(err)
				}
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.complete || f.starts != 2 || f.abandons != 1 || len(f.puts) != 2 {
				t.Fatalf("restart failed: %v", f.calls)
			}
		})
	}
}

func TestRecoverableFailureRestartsOnlyAfterCooldown(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	f.finishYields = 100
	m, err := NewManager(c.dir, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(rawInput(t, []byte("cooldown synthetic\n"))); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitAbandoned(t, f)
	waitStatus(t, m, func(s Status) bool { return !s.Busy })
	f.mu.Lock()
	calls := len(f.calls)
	f.finishYields = 0
	f.mu.Unlock()
	for range 3 {
		m.Wake()
		time.Sleep(10 * time.Millisecond)
	}
	f.mu.Lock()
	changed := len(f.calls) != calls
	f.mu.Unlock()
	if changed {
		t.Fatal("tight recovery loop")
	}
	m.mu.Lock()
	future := time.Now().Add(24 * time.Hour)
	m.now = func() time.Time { return future }
	m.mu.Unlock()
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.complete || f.starts != 2 {
		t.Fatal("cooldown did not recover")
	}
}

func TestStoppedAttemptMarkerExpiresAndMigrates(t *testing.T) {
	for _, marker := range []string{"abandoned\n", time.Now().Add(-time.Minute).Format(time.RFC3339Nano)} {
		t.Run(marker, func(t *testing.T) {
			c, f := newRawContract(t)
			_ = c.saveToken(testToken)
			f.interrupt = 0
			in := rawInput(t, []byte("recoverable expired attempt\n"))
			_, source, _, _ := metadata(in.Nights)
			if err := c.UploadRaw(t.Context(), in); err == nil {
				t.Fatal("expected interruption")
			}
			if err := c.AbandonRaw(t.Context(), source.SHA256); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(c.dir, "abandoned-"+source.SHA256), []byte(marker), 0600); err != nil {
				t.Fatal(err)
			}
			if err := c.UploadRaw(t.Context(), in); err != nil {
				t.Fatal("expired/legacy marker blocks recovery:", err)
			}
			if !f.complete || f.starts != 2 {
				t.Fatal("owner restart not completed")
			}
		})
	}
}

func TestSameRawNightReversionKeepsLatestSnapshot(t *testing.T) {
	m, _, _, in, release := heldRawUpload(t)
	next := RawInput{Path: in.Path, Nights: append([]NightFile(nil), in.Nights...)}
	next.Nights[0].Bytes = append(append([]byte(nil), next.Nights[0].Bytes...), '\n')
	if err := m.Enqueue(next); err != nil {
		t.Fatal(err)
	}
	if err := m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	current := m.state.Jobs[0].Input.Nights[0]
	m.mu.Unlock()
	release()
	if string(current.Bytes) != string(in.Nights[0].Bytes) {
		t.Fatal("original job ID hid the latest night snapshot")
	}
}

func TestSameRawNightUpdateKeepsInflightUpload(t *testing.T) {
	for _, secondNight := range []bool{false, true} {
		t.Run(map[bool]string{false: "rescore-whitespace", true: "second-night"}[secondNight], func(t *testing.T) {
			m, c, f, in, release := heldRawUpload(t)
			next := RawInput{Path: in.Path, Nights: append([]NightFile(nil), in.Nights...)}
			if secondNight {
				next.Nights[0].Name = "raid-second.json"
				next.Nights[0].Bytes = []byte(strings.ReplaceAll(string(in.Nights[0].Bytes), strings.Repeat("a", 64), strings.Repeat("c", 64)))
			} else {
				next.Nights[0].Bytes = append(append([]byte(nil), in.Nights[0].Bytes...), '\n')
			}
			if err := m.Enqueue(next); err != nil {
				t.Fatal(err)
			}
			release()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && (s.Pending == 0 || strings.Contains(s.Message, "stopped")) })
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.complete || f.abandons != 0 || f.starts != 1 || len(f.puts) != 1 {
				t.Fatalf("same raw was cancelled/restarted: complete=%v abandon=%d start=%d puts=%d", f.complete, f.abandons, f.starts, len(f.puts))
			}
			if m.Status().Pending != 0 {
				t.Fatal("updated night job lost or stuck")
			}
			_, source, _, _ := metadata(in.Nights)
			if _, err := os.Stat(filepath.Join(c.dir, "abandoned-"+source.SHA256)); !os.IsNotExist(err) {
				t.Fatal("same raw retired")
			}
			n := 0
			for _, call := range f.calls {
				if strings.Contains(call, "raid-nights/upload-url") {
					n++
				}
			}
			if n != 1 {
				t.Fatal("member permission refusal was hammered by updated night work")
			}
		})
	}
}
