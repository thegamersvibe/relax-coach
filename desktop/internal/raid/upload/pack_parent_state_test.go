package upload

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These states and content-addressed packs were emitted by the unchanged parent
// writer (6889cb7). Only its temporary source pathname was made relative.
func TestPackParentPersistedQueueFormats(t *testing.T) {
	for _, tc := range []struct {
		name   string
		format int
		calls  string
	}{{"pending", 2, "night,raw,pack"}, {"attempted", 1, "night,pack"}} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := filepath.Join("testdata", "parent-pack-queue")
			data, err := os.ReadFile(filepath.Join(fixture, tc.name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var saved map[string]json.RawMessage
			if err = json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			var jobs []map[string]json.RawMessage
			if err = json.Unmarshal(saved["jobs"], &jobs); err != nil || len(jobs) != 1 {
				t.Fatal("invalid parent fixture", err)
			}
			_, pinned := jobs[0]["packFormat"]
			if pinned != (tc.name == "attempted") {
				t.Fatal("parent fixture lost omitted/pinned distinction")
			}
			dir := t.TempDir()
			source := filepath.Join(dir, "source.log")
			if err = os.WriteFile(source, []byte("synthetic log\n"), 0600); err != nil {
				t.Fatal(err)
			}
			old := time.Now().Add(-10 * time.Minute)
			if err = os.Chtimes(source, old, old); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"Input", "rawInput"} {
				if raw, ok := jobs[0][key]; ok {
					var input map[string]json.RawMessage
					if err = json.Unmarshal(raw, &input); err != nil {
						t.Fatal(err)
					}
					input["Path"], _ = json.Marshal(source)
					jobs[0][key], _ = json.Marshal(input)
				}
			}
			saved["jobs"], _ = json.Marshal(jobs)
			data, _ = json.Marshal(saved)
			if err = os.WriteFile(filepath.Join(dir, "upload-state.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(fixture)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), "pack-") {
					b, e := os.ReadFile(filepath.Join(fixture, entry.Name()))
					if e != nil {
						t.Fatal(e)
					}
					if e = os.WriteFile(filepath.Join(dir, entry.Name()), b, 0600); e != nil {
						t.Fatal(e)
					}
				}
			}
			f := &packTransport{testTransport: testTransport{linked: true}, officer: true}
			m, err := NewManager(dir, f)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if tc.name == "attempted" {
				due := m.state.Jobs[0].RetryAfter
				m.now = func() time.Time { return due }
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			m.Close()
			f.mu.Lock()
			format, calls := f.lastFormat, strings.Join(f.calls, ",")
			f.mu.Unlock()
			if format != tc.format || calls != tc.calls {
				t.Fatal("parent queue resumed incorrectly", format, calls)
			}
			t.Logf("parent %s: format %d, calls=%s", tc.name, format, calls)
		})
	}
}
