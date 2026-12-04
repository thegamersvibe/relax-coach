package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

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
