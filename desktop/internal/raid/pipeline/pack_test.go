package pipeline

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// syntheticRaid is one complete invented boss pull in a 40-player instance,
// never a captured or anonymized player log.
func syntheticRaid(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	line(1000, "ENCOUNTER_START", fixture.Number(700001), fixture.Text("Practice Keeper"), "1", "40", "555")
	line(1001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
	fields := append(fixture.Actor(p), fixture.Actor(boss)...)
	fields = append(fields, "900001", fixture.Text("Practice Bolt"), "0x4")
	line(29999, "SPELL_CAST_SUCCESS", fields...)
	fields = append(fields, fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	fields = append(fields, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
	line(30000, "SPELL_DAMAGE", fields...)
	swing := append(fixture.Actor(boss), fixture.Actor(p)...)
	swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
	line(31000, "SWING_DAMAGE_LANDED", swing...)
	line(61000, "ENCOUNTER_END", fixture.Number(700001), fixture.Text("Practice Keeper"), "1", "40", "1", "60000")
	line(400000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// captureProbe lists dirs' capture files from the RulesLine hook, which the
// page builder calls while the run's capture is open (after the last fight,
// before the packs are written).
func captureProbe(t *testing.T, seen map[string]bool, dirs ...string) func(cfg.Config) string {
	return func(cfg.Config) string {
		for _, dir := range dirs {
			found, err := filepath.Glob(filepath.Join(dir, "relax-browse-*"))
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range found {
				seen[f] = true
			}
		}
		return ""
	}
}

func onePublished(t *testing.T, nights []Night) Night {
	t.Helper()
	var out []Night
	for _, n := range nights {
		if n.Status == StatusPublished {
			out = append(out, n)
		}
	}
	if len(out) != 1 {
		t.Fatalf("published nights=%d", len(out))
	}
	return out[0]
}

func packFormats(t *testing.T, n Night) []int {
	t.Helper()
	out := []int{}
	for _, p := range n.Packs {
		var m struct {
			FormatVersion int `json:"formatVersion"`
		}
		if err := json.Unmarshal(p.Manifest, &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m.FormatVersion)
	}
	return out
}

// Options.TempDir holds the pack capture while the log is read; the capture is
// removed when Build returns. Without it the capture stays in the OS temp
// directory, as the app has always kept it.
func TestBuildPackCaptureDirectory(t *testing.T) {
	osTemp := t.TempDir()
	dir := t.TempDir()
	// os.TempDir reads TMPDIR on Unix and TMP, then TEMP, on Windows.
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, osTemp)
	}
	for _, tc := range []struct {
		name, tempDir, want, never string
	}{
		{"explicit", dir, dir, osTemp},
		{"default", "", osTemp, dir},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen := map[string]bool{}
			nights, err := Build(bytes.NewReader(syntheticRaid(t)), nil, testConfig(t), Options{Engine: "test-engine", TempDir: tc.tempDir, RulesLine: captureProbe(t, seen, osTemp, dir)})
			if err != nil {
				t.Fatal(err)
			}
			if n := onePublished(t, nights); n.PackError != "" || len(n.Packs) == 0 {
				t.Fatalf("no packs: %q", n.PackError)
			}
			if len(seen) != 1 {
				t.Fatalf("capture files seen while reading: %v", seen)
			}
			for f := range seen {
				if filepath.Dir(f) != tc.want {
					t.Fatalf("capture %s, want it in %s (never %s)", f, tc.want, tc.never)
				}
				if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("capture %s left after Build: %v", f, err)
				}
			}
		})
	}
}

// Options.PackFormats chooses the formats built. A format-2 failure makes a
// PackError only when format 2 is built: nil (the app) still builds 1 then 2.
func TestBuildPackFormats(t *testing.T) {
	failTwo := func(r *browse.Registry, in browse.Input) (browse.Pack, error) {
		if in.FormatVersion == 2 {
			return browse.Pack{}, errors.New("synthetic format-2 failure")
		}
		return r.Encode(in)
	}
	for _, tc := range []struct {
		name      string
		formats   []int
		failTwo   bool
		want      []int
		packError bool
	}{
		{"app_default", nil, false, []int{1, 2}, false},
		{"format_one_only", []int{1}, false, []int{1}, false},
		{"app_default_format_two_fails", nil, true, []int{1}, true},
		{"format_one_only_format_two_fails", []int{1}, true, []int{1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.failTwo {
				old := encodePack
				encodePack = failTwo
				t.Cleanup(func() { encodePack = old })
			}
			nights, err := Build(bytes.NewReader(syntheticRaid(t)), nil, testConfig(t), Options{Engine: "test-engine", PackFormats: tc.formats})
			if err != nil {
				t.Fatal(err)
			}
			n := onePublished(t, nights)
			if got := packFormats(t, n); !reflect.DeepEqual(got, tc.want) || (n.PackError != "") != tc.packError {
				t.Fatalf("formats=%v packError=%q, want formats=%v packError=%t", got, n.PackError, tc.want, tc.packError)
			}
		})
	}
}
