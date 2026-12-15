package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCLIAgedJournalExitsRetryWithHash(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the raid worker is a Linux one-shot service; on Windows lockState refuses every run (internal/raidworker/lock_windows.go)")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/ping") {
			io.WriteString(w, `{"ok":true}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/waiting") {
			io.WriteString(w, `{"nights":[],"next":null}`)
			return
		}
		var body struct{ Action string }
		json.NewDecoder(r.Body).Decode(&body)
		if body.Action == "verify_jobs" {
			io.WriteString(w, `{"jobs":[],"next":null}`)
			return
		}
		w.WriteHeader(503)
		io.WriteString(w, `{"error":"try_again"}`)
	}))
	defer srv.Close()
	dir := t.TempDir()
	token, state := filepath.Join(dir, "token"), filepath.Join(dir, "state")
	if err := os.WriteFile(token, []byte("fhw_"+strings.Repeat("x", 43)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	b, _ := json.Marshal(map[string]any{hash: map[string]any{"runs": 3}})
	if err := os.WriteFile(filepath.Join(state, "pending.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"RAID_WORKER_SITE_URL": srv.URL, "RAID_WORKER_TOKEN_FILE": token, "RAID_WORKER_STATE_DIR": state, "RAID_WORKER_MAX_JOBS": "1"}
	var out bytes.Buffer
	rc := command(context.Background(), []string{"run-once"}, func(k string) string { return env[k] }, &out)
	if rc != 4 || !strings.Contains(out.String(), hash) || !strings.Contains(out.String(), `"overdue":true`) || !strings.Contains(out.String(), "retry_required") {
		t.Fatalf("aged publication silently succeeded: rc=%d %s", rc, out.String())
	}
}

func TestCLIUsageNeverEchoesArguments(t *testing.T) {
	var out bytes.Buffer
	rc := command(context.Background(), []string{"run-once", "--token=secret-value"}, func(string) string { return "" }, &out)
	if rc != 2 || strings.Contains(out.String(), "secret-value") {
		t.Fatalf("rc=%d output=%s", rc, out.String())
	}
}
func TestCLIDryRunNeedsNoTokenRead(t *testing.T) {
	env := map[string]string{"RAID_WORKER_SITE_URL": "http://127.0.0.1:1234", "RAID_WORKER_TOKEN_FILE": "not-read", "RAID_WORKER_STATE_DIR": "not-created"}
	var out bytes.Buffer
	rc := command(context.Background(), []string{"run-once", "--dry-run"}, func(k string) string { return env[k] }, &out)
	if rc != 0 || !strings.Contains(out.String(), `"dry_run":true`) {
		t.Fatalf("rc=%d output=%s", rc, out.String())
	}
}
