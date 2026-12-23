package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// zoneExitLog's outdoor boss naming map 1 (instead of 0) after the legacy
// exit, with no map-1 zone line before the pull. With openWorldFirst, one
// map-1 difficulty-0 line right after the file header, before raid 1.
func unlistedBossLog(t *testing.T, openWorldFirst bool) []byte {
	t.Helper()
	raw := zoneExitLog(t, exitThenOutdoorBossThenSecondRun)
	start := []byte(`ENCOUNTER_START,700009,"` + outdoorBoss + `",1,40,0`)
	if bytes.Count(raw, start) != 1 {
		t.Fatal("fixture: want one outdoor boss pull naming instance 0")
	}
	raw = bytes.Replace(raw, start, []byte(`ENCOUNTER_START,700009,"`+outdoorBoss+`",1,40,1`), 1)
	if !openWorldFirst {
		return raw
	}
	var seen bytes.Buffer
	if err := fixture.Write(&seen, time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC), 0, "ZONE_CHANGE", "1", fixture.Text("Synthetic Fields"), "0"); err != nil {
		t.Fatal(err)
	}
	header := bytes.IndexByte(raw, '\n') + 1
	return bytes.Join([][]byte{raw[:header], seen.Bytes(), raw[header:]}, nil)
}

// Review repro (b): a legacy exit, then Field Warden (difficulty 1, 40
// players) naming map 1, which instances.json does not list. The source reads
// the two raids only, as with the instance-0 pull; each trimmed copy reads
// back as its source night, and the pipeline publishes exactly those two
// nights, neither holding the outdoor boss.
func TestUnlistedOutdoorBossOpensNoNight(t *testing.T) {
	for _, openWorldFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "no_map_line", true: "map_1_seen_before_raid_1"}[openWorldFirst], func(t *testing.T) {
			raw := unlistedBossLog(t, openWorldFirst)
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != 2 {
				t.Fatalf("runs=%d want 2 err=%v", len(runs), err)
			}
			legacy, err := Analyze(context.Background(), bytes.NewReader(zoneExitLog(t, exitThenOutdoorBossThenSecondRun)), rules(t))
			if err != nil || len(legacy) != 2 {
				t.Fatalf("legacy runs=%d err=%v", len(legacy), err)
			}
			for i, run := range runs {
				if run.Bosses != 1 || run.NightID != legacy[i].NightID || bytes.Contains(run.Night.Bytes, []byte(outdoorBoss)) {
					t.Fatalf("run %d differs from the instance-0 reading or holds the outdoor boss", i)
				}
				_, reparsed := trimAndReparse(t, raw, run)
				if err := trimmedNightEquivalent(run, reparsed); err != nil {
					t.Fatalf("run %d: %v (trimmed copy parses as %d runs)", i, err, len(reparsed))
				}
				assertWholeNightEqual(t, run, reparsed[0])
			}
			nights, err := pipeline.Build(bytes.NewReader(raw), nil, rules(t), pipeline.Options{Engine: Version, PackFormats: []int{2}})
			if err != nil {
				t.Fatal(err)
			}
			published := 0
			for _, n := range nights {
				if n.Status != pipeline.StatusPublished {
					continue
				}
				published++
				if n.PackError != "" || bytes.Contains(n.File.Bytes, []byte(outdoorBoss)) {
					t.Fatalf("published night holds the outdoor boss or has no pack: %q", n.PackError)
				}
			}
			if published != 2 {
				t.Fatalf("published nights=%d want 2", published)
			}
		})
	}
}

// Review repro (c): the same log with one map-1 difficulty-0 line before raid
// 1. Raid 2's trimmed copy reads as raid 2 alone, so the worker publishes it.
// Under S2 (R9) it is header + raid 1's exit + its range from raid 2's
// zone-in, without the outdoor pull.
func TestLaterRaidAfterUnlistedOutdoorBossPublishes(t *testing.T) {
	raw := unlistedBossLog(t, true)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 2 {
		t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
	}
	trimmed, reparsed := trimAndReparse(t, raw, runs[1])
	if err := trimmedNightEquivalent(runs[1], reparsed); err != nil {
		t.Fatalf("raid 2: %v (trimmed copy parses as %d runs)", err, len(reparsed))
	}
	exit := zoneExitLine(t, raw, firstExit)
	header := raw[:bytes.IndexByte(raw, '\n')+1]
	want := s2Layout(t, raw, exit, runs[1])
	if !bytes.Contains(raw[runs[1].offset:raid2ZoneIn(t, raw)], []byte(outdoorBoss)) || bytes.Contains(trimmed, []byte(outdoorBoss)) {
		t.Fatal("fixture: the outdoor pull must lie in raid 2's gap and outside its S2 copy")
	}
	alone := append(append([]byte{}, header...), raw[lineStart(raw, bytes.LastIndex(raw, []byte(`ZONE_CHANGE,555,`))):]...)
	f := newFakeSite(t, alone, withNextSession(t, raw))
	if f.night != runs[1].NightID {
		t.Fatal("fixture: raid 2 alone is not the source's second night")
	}
	sharedNightSource(t, f, raw, []string{runs[0].NightID, runs[1].NightID})
	c := outputConfig(t, f, newNightOutputStore(), want)
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 1 || f.starts != 1 {
		t.Fatalf("raid 2 after an unlisted outdoor boss was not published: %+v %v", s, err)
	}
	assertNightOutput(t, f, want, []byte(nextSession), []string{f.sources[0].Manifest.RawHash, f.sources[1].Manifest.RawHash})
}

// The pages carry the file-wide count of boss pulls the listing gate left
// outside (Field Warden naming unlisted map 1: one pull); the page JSON
// names the count only when it is not zero, so logs without such a pull
// keep their page bytes.
func TestUnlistedOutdoorBossCountedOnPages(t *testing.T) {
	for _, tc := range []struct {
		name  string
		raw   []byte
		pulls int64
	}{
		{"unlisted_map_1", unlistedBossLog(t, false), 1},
		{"instance_0", zoneExitLog(t, exitThenOutdoorBossThenSecondRun), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pages, err := pipeline.ReadPagesSelected(bytes.NewReader(tc.raw), nil, rules(t), pipeline.Options{Engine: Version}, "", -1)
			if err != nil || len(pages) != 2 {
				t.Fatalf("pages=%d err=%v", len(pages), err)
			}
			for i, p := range pages {
				j, err := json.Marshal(p)
				if err != nil {
					t.Fatal(err)
				}
				named := bytes.Contains(j, []byte(`"UnlistedInstancePulls"`))
				if p.UnlistedInstancePulls != tc.pulls || named != (tc.pulls != 0) {
					t.Fatalf("page %d: unlisted pulls=%d named in JSON=%v want %d", i, p.UnlistedInstancePulls, named, tc.pulls)
				}
			}
		})
	}
}
