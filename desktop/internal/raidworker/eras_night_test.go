package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

const (
	eraFirst  = `"external:forever-logs:2026-02-01"`
	eraSecond = `"external:warcraft-logs:2026-02-09"`
	eraThird  = `"external:warcraft-logs:2026-02-11"`
)

func eraConfig(t *testing.T, rows []eraFile) cfg.Config {
	t.Helper()
	c, err := cfg.Load(eraRulesDir(t, rows))
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

// wantEra checks that the night's outside labels are all want, n of them.
func wantEra(t *testing.T, night []byte, want string, n int) {
	t.Helper()
	if got, all := bytes.Count(night, []byte(want)), bytes.Count(night, []byte(`"external:`)); got != n || all != n {
		t.Fatalf("%d labels %s of %d outside labels, want %d of %d", got, want, all, n, n)
	}
}

// zonedLog is the same moment written by a logger in another UTC offset.
func zonedLog(t *testing.T, raw []byte, offset string, hours int) []byte {
	t.Helper()
	lines := strings.Split(string(shiftedLog(t, raw, time.Duration(hours-4)*time.Hour)), "\r\n")
	for i, l := range lines {
		if l == "" {
			continue
		}
		stamp, body, ok := strings.Cut(l, "  ")
		if !ok || !strings.HasSuffix(stamp, "4") {
			t.Fatalf("stamp %q", stamp)
		}
		lines[i] = strings.TrimSuffix(stamp, "4") + offset + "  " + body
	}
	return []byte(strings.Join(lines, "\r\n"))
}

// The first boss pull's start in UTC picks the row: "from" counts, "until"
// does not, and the logger's zone does not matter.
func TestEraBoundaryIsUTCFirstPull(t *testing.T) {
	c := eraConfig(t, eraRows(t))
	raw := workerAbsorbLog(t, c, 0)
	for _, zone := range []struct {
		offset string
		hours  int
	}{{"4", 4}, {"0", 0}, {"-5", -5}} {
		for _, at := range []struct {
			shift time.Duration
			want  string
		}{
			{-1001 * time.Millisecond, eraFirst}, {-1000 * time.Millisecond, eraSecond}, {-999 * time.Millisecond, eraSecond},
			{20*time.Hour - 1001*time.Millisecond, eraSecond}, {20*time.Hour - 1000*time.Millisecond, eraThird}, {20*time.Hour - 999*time.Millisecond, eraThird},
		} {
			t.Run(zone.offset+"/"+at.shift.String(), func(t *testing.T) {
				runs, err := Analyze(context.Background(), bytes.NewReader(zonedLog(t, shiftedLog(t, raw, at.shift), zone.offset, zone.hours)), c)
				if err != nil || len(runs) != 1 {
					t.Fatalf("runs=%d err=%v", len(runs), err)
				}
				wantEra(t, runs[0].Night.Bytes, at.want, 1)
			})
		}
	}
}

// twoKills is one night with a second kill five minutes after the first.
func twoKills(t *testing.T, raw []byte) []byte {
	t.Helper()
	pull, exit := bytes.Index(raw, []byte("ENCOUNTER_START")), bytes.LastIndex(raw, []byte("ZONE_CHANGE"))
	pull, exit = bytes.LastIndexByte(raw[:pull], '\n')+1, bytes.LastIndexByte(raw[:exit], '\n')+1
	return bytes.Join([][]byte{raw[:exit], shiftedLog(t, raw[pull:], 5*time.Minute)}, nil)
}

// A night uses one file, chosen by its start: past midnight, and with a
// version change between two of its kills.
func TestEraOneFilePerNight(t *testing.T) {
	c := eraConfig(t, eraRows(t))
	raw := twoKills(t, workerAbsorbLog(t, c, 0))
	for name, at := range map[string]struct {
		shift time.Duration
		want  string
	}{
		"past_midnight":   {8*time.Hour - 3*time.Minute, eraSecond},  // 23:57Z to 00:03Z
		"across_a_change": {20*time.Hour - 3*time.Minute, eraSecond}, // the third row starts at the second kill's pull
		"across_first":    {-3 * time.Minute, eraFirst},
	} {
		t.Run(name, func(t *testing.T) {
			runs, err := Analyze(context.Background(), bytes.NewReader(shiftedLog(t, raw, at.shift)), c)
			if err != nil || len(runs) != 1 || runs[0].Bosses != 2 {
				t.Fatalf("runs=%d err=%v", len(runs), err)
			}
			wantEra(t, runs[0].Night.Bytes, at.want, 2)
		})
	}
}

// One log with two nights from two versions: each night gets its own file, and
// the page builder writes the worker's bytes.
func TestEraTwoNightsInOneLog(t *testing.T) {
	c := eraConfig(t, eraRows(t))
	raw := workerAbsorbLog(t, c, 0)
	raw = append(append([]byte{}, raw...), shiftedLog(t, raw, 24*time.Hour)...)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), c)
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs=%d err=%v", len(runs), err)
	}
	nights, err := pipeline.Build(bytes.NewReader(raw), nil, c, pipeline.Options{Engine: Version, PackFormats: []int{2}})
	if err != nil || len(nights) != 2 {
		t.Fatalf("nights=%d err=%v", len(nights), err)
	}
	for i, want := range []string{eraSecond, eraThird} {
		wantEra(t, runs[i].Night.Bytes, want, 1)
		wantEra(t, nights[i].File.Bytes, want, 1)
		if !bytes.Equal(runs[i].Night.Bytes, nights[i].File.Bytes) {
			t.Fatalf("night %d: the worker and the page builder differ", i)
		}
	}
}

// A wipe is never compared with public kills, in any row.
func TestEraWipeHasNoOutsideLabel(t *testing.T) {
	c := eraConfig(t, eraRows(t))
	raw := workerAbsorbLog(t, c, 0)
	wipe := bytes.Replace(raw, []byte(",1,10,1,60000"), []byte(",1,10,0,60000"), 1)
	if bytes.Equal(raw, wipe) {
		t.Fatal("fixture: no kill line")
	}
	for i, want := range []string{eraFirst, eraSecond, eraThird} {
		shift := []time.Duration{-time.Hour, 0, 24 * time.Hour}[i]
		for _, night := range []struct {
			raw []byte
			n   int
		}{{raw, 1}, {wipe, 0}} {
			runs, err := Analyze(context.Background(), bytes.NewReader(shiftedLog(t, night.raw, shift)), c)
			if err != nil || len(runs) != 1 {
				t.Fatalf("runs=%d err=%v", len(runs), err)
			}
			wantEra(t, runs[0].Night.Bytes, want, night.n)
		}
	}
}

// The publication names the picked version and the night does not move,
// whichever baseline the site sends.
func TestEraPublishNamesPickedVersion(t *testing.T) {
	dir := eraRulesDir(t, eraRows(t))
	raw := workerAbsorbLog(t, rules(t), 0)
	var first []byte
	for name, baseline := range map[string]*siteDoc{
		"site_file":  {"2026-01-02.1", fixtureBytes(t, "baseline-body.json")},
		"other_file": {"2026-02-20.1", eraBody(t, "2026-02-20.1", true)},
		"no_file":    nil,
	} {
		f := newFakeSite(t, raw)
		f.scoreConfig = &fakeScoreConfig{rules: fixtureConfig(t).rules, baseline: baseline}
		z := withScore(f, 1)
		z.publishEnabled = true
		c := scoreConfig(t, f, ScorePublish)
		c.RulesDir = dir
		if _, err := Run(context.Background(), c, io.Discard); err != nil || len(z.publishBodies) != 1 || z.published == nil {
			t.Fatalf("%s: err=%v publishes=%d", name, err, len(z.publishBodies))
		}
		var body struct {
			Scored struct {
				BaselineVersion *string `json:"baselineVersion"`
				RulesRevision   *int64  `json:"rulesRevision"`
			} `json:"scored"`
		}
		if err := json.Unmarshal(z.publishBodies[0], &body); err != nil {
			t.Fatal(err)
		}
		if v := body.Scored.BaselineVersion; v == nil || *v != "2026-02-09.2" || body.Scored.RulesRevision == nil || *body.Scored.RulesRevision != 7 {
			t.Errorf("%s: scored %s", name, z.publishBodies[0][bytes.Index(z.publishBodies[0], []byte(`"scored"`)):])
		}
		wantEra(t, z.published, eraSecond, 1)
		if first == nil {
			first = z.published
		} else if !bytes.Equal(first, z.published) {
			t.Fatalf("%s: the site's file changed a night the table covers", name)
		}
	}
}

// The table is part of the config identity: a half-finished publication is
// never resumed under another table.
func TestEraTableChangesConfigIdentity(t *testing.T) {
	identity := func(edit func([]byte) []byte) string {
		f, c := identitySite(t, fixtureConfig(t))
		c.RulesDir = eraRulesDir(t, eraRows(t))
		path := filepath.Join(c.RulesDir, "eras", "index.json")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, edit(b), 0600); err != nil {
			t.Fatal(err)
		}
		f.failAt = "start" // the start's reply is lost, so the entry stays
		_, _ = Run(context.Background(), c, io.Discard)
		entries := readJournal(t, c)
		if len(entries) != 1 {
			t.Fatalf("journal=%v", entries)
		}
		for _, p := range entries {
			return p.Config
		}
		return ""
	}
	same := func(b []byte) []byte { return b }
	one, again := identity(same), identity(same)
	other := identity(func(b []byte) []byte {
		return bytes.Replace(b, []byte("2026-01-03T12:00:00Z"), []byte("2026-01-03T13:00:00Z"), 2)
	})
	if one != again {
		t.Fatalf("the same table gives two identities: %q %q", one, again)
	}
	if one == other {
		t.Fatalf("another table kept the identity %q", one)
	}
}
