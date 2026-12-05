package raidworker

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestMemoryCeilingConfig(t *testing.T) {
	env := map[string]string{"RAID_WORKER_SITE_URL": "https://example.invalid", "RAID_WORKER_TOKEN_FILE": "worker.token", "RAID_WORKER_STATE_DIR": "state"}
	get := func(k string) string { return env[k] }
	c, e := FromEnv(get)
	if c.Budget != 15*time.Minute {
		t.Fatalf("large multi-source merge default budget=%v", c.Budget)
	}
	if e != nil || c.MemoryBytes != 512<<20 {
		t.Fatalf("default memory=%d err=%v", c.MemoryBytes, e)
	}
	env["RAID_WORKER_MEMORY_MIB"] = "128"
	c, e = FromEnv(get)
	if e != nil || c.MemoryBytes != 128<<20 {
		t.Fatal("configured memory not used")
	}
	for _, bad := range []string{"0", "63", "-1", "garbage", "8193"} {
		env["RAID_WORKER_MEMORY_MIB"] = bad
		if _, e = FromEnv(get); e != ErrConfig {
			t.Fatal("invalid memory ceiling accepted")
		}
	}
}

func TestMemoryRefusalReturnsNoAnalysis(t *testing.T) {
	var b bytes.Buffer
	writeScaleNight(t, &b, 1, 200, 3)
	got, e := analyze(context.Background(), bytes.NewReader(b.Bytes()), rules(t), 64<<20)
	if e != ErrMemory || got != nil {
		t.Fatalf("memory refusal: runs=%d error=%v", len(got), e)
	}
}
