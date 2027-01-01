package raidworker

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// refusedForDeaths asserts that app and worker both refuse raid night number
// night of raw because its death lines don't add up, and that the app says what
// an officer can do.
func refusedForDeaths(t *testing.T, raw []byte, c cfg.Config, night int) {
	t.Helper()
	all, err := analyze(context.Background(), bytes.NewReader(raw), c, defaultMemoryBytes)
	if err != nil || len(all) <= night || !all[night].Ambiguous {
		t.Fatalf("worker: %d nights, %v; want night %d refused", len(all), err, night)
	}
	pages, err := pipeline.ReadPages(bytes.NewReader(raw), nil, c, pipeline.Options{Engine: Version, PackFormats: []int{}})
	if err != nil {
		t.Fatal(err)
	}
	raids := 0
	for _, p := range pages {
		if p.Kind() != model.RunRaid {
			continue
		}
		if raids == night {
			if len(p.NightFile.Bytes) != 0 || !strings.Contains(p.NightFileError, "the log's death lines don't add up") ||
				!strings.HasSuffix(p.NightFileError, "Ask another raider who logged this raid to upload their log.") {
				t.Fatalf("app: night %d has %d bytes and says %q", night, len(p.NightFile.Bytes), p.NightFileError)
			}
			return
		}
		raids++
	}
	t.Fatalf("app: no raid night %d", night)
}

// withoutLastDeath is raw without its last UNIT_DIED line: the same log with
// nothing stamped after the run's end.
func withoutLastDeath(t *testing.T, raw []byte) []byte {
	t.Helper()
	at := bytes.LastIndex(raw, []byte(" UNIT_DIED,"))
	if at < 0 {
		t.Fatal("fixture: no death line")
	}
	from := bytes.LastIndexByte(raw[:at], '\n') + 1
	to := at + bytes.IndexByte(raw[at:], '\n') + 1
	return bytes.Join([][]byte{raw[:from], raw[to:]}, nil)
}
