package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func nightDocument(t *testing.T, a Analysis) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(a.Night.Bytes, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func assertWholeNightEqual(t *testing.T, before, after Analysis) {
	t.Helper()
	a, b := nightDocument(t, before), nightDocument(t, after)
	for _, k := range []string{"contentHash", "sourceLog"} {
		delete(a, k)
		delete(b, k)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("trim changed the canonical night beyond contentHash/sourceLog")
	}
}

// Independently generated prelude ownership, not a captured log. Only the pet
// deals spell damage; dropping the summon loses its owner's measured score.
func preludePetLog(t *testing.T) []byte {
	t.Helper()
	owner := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	pet := model.Actor{ID: "Pet-0-0-0-0-900009-00000003", Name: "Training Familiar", Flags: 0x1111}
	fields := append(fixture.Actor(owner), fixture.Actor(pet)...)
	fields = append(fields, "900009", fixture.Text("Summon Training Familiar"), "0x1")
	var summon bytes.Buffer
	if err := fixture.Write(&summon, time.Date(2026, 1, 2, 19, 0, 0, 500000000, time.UTC), 0, "SPELL_SUMMON", fields...); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	for _, line := range bytes.SplitAfter(syntheticLog(t, true, false), []byte{'\n'}) {
		if bytes.Contains(line, []byte("  ENCOUNTER_START,")) {
			out.Write(summon.Bytes())
		}
		if bytes.Contains(line, []byte("  SPELL_CAST_SUCCESS,")) {
			// The owner's cast is a warrior spell (class-spells.json): his class
			// lets the boss melee share make him the tank on this raid.
			line = bytes.Replace(line, []byte(",900001,"), []byte(",20569,"), 1)
		}
		if bytes.Contains(line, []byte("  SPELL_DAMAGE,")) {
			line = bytes.Replace(line, []byte(owner.ID), []byte(pet.ID), 1)
			line = bytes.Replace(line, []byte(owner.Name), []byte(pet.Name), 1)
			line = bytes.Replace(line, []byte("0x511"), []byte("0x1111"), 1)
		}
		out.Write(line)
	}
	return out.Bytes()
}

func preludeTrashLog(t *testing.T) []byte {
	t.Helper()
	raw := syntheticLog(t, true, false)
	lines := bytes.SplitAfter(raw, []byte{'\n'})
	var out bytes.Buffer
	out.Write(shiftedLog(t, lines[0], -time.Hour))
	out.Write(shiftedLog(t, lines[1], -time.Hour))
	for _, line := range bytes.SplitAfter(syntheticLog(t, false, false), []byte{'\n'}) {
		if bytes.Contains(line, []byte("  SPELL_AURA_APPLIED,")) {
			out.Write(shiftedLog(t, line, -time.Hour-28*time.Second))
		}
	}
	for _, line := range lines {
		if bytes.Contains(line, []byte("  SWING_DAMAGE_LANDED,")) {
			out.Write(shiftedLog(t, line, -30*time.Minute-31*time.Second))
			out.Write(shiftedLog(t, line, -30*time.Minute-26*time.Second))
		}
	}
	out.Write(bytes.Join(lines[2:], nil))
	return out.Bytes()
}

func trimAndAnalyze(t *testing.T, raw []byte, a Analysis) ([]byte, Analysis) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "source.log")
	if err := os.WriteFile(src, raw, 0600); err != nil {
		t.Fatal(err)
	}
	path, err := trimNight(context.Background(), dir, src, a)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := Analyze(context.Background(), bytes.NewReader(b), rules(t))
	if err != nil || len(runs) != 1 {
		t.Fatalf("trim reparse: runs=%d error=%v", len(runs), err)
	}
	return b, runs[0]
}

func TestNightBoundaryContextMatchesWholeSource(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"metadata", syntheticLog(t, true, true)},
		{"late_trash", preludeTrashLog(t)},
		{"pet_owner", preludePetLog(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runs, err := Analyze(context.Background(), bytes.NewReader(tc.raw), rules(t))
			if err != nil || len(runs) != 1 {
				t.Fatal("whole-source setup", err)
			}
			before := nightDocument(t, runs[0])
			if before["gameBuild"] != "1.15.8" || before["raid"].(map[string]any)["name"] != "Synthetic Hall" {
				t.Fatal("fixture lacks metadata")
			}
			if tc.name == "late_trash" && before["fights"].([]any)[0].(map[string]any)["partial"] != false {
				t.Fatal("fixture lacks complete trash pull")
			}
			if tc.name == "pet_owner" {
				n := before["players"].(map[string]any)["SampleA-TestRealm"].(map[string]any)["night"].(map[string]any)
				// The lone tank's coverage, 21.875/42.5 since 1.9.11 C1/C2.
				if n["coverage"] != 0.51 || n["score"] != float64(100) {
					t.Fatal("fixture lacks measured owner score")
				}
			}
			b, after := trimAndAnalyze(t, tc.raw, runs[0])
			if !bytes.HasPrefix(b, bytes.SplitAfter(tc.raw, []byte{'\n'})[0]) {
				t.Error("lost file header")
			}
			assertWholeNightEqual(t, runs[0], after)
		})
	}
}

func TestPublishedNightMatchesWholeSource(t *testing.T) {
	for _, baseline := range []bool{false, true} {
		for _, tc := range []struct {
			name string
			raw  []byte
		}{
			{"metadata", syntheticLog(t, true, false)}, {"trash", preludeTrashLog(t)}, {"ownership", preludePetLog(t)},
		} {
			t.Run(fmt.Sprintf("%s/baseline=%t", tc.name, baseline), func(t *testing.T) {
				whole, err := Analyze(context.Background(), bytes.NewReader(tc.raw), rules(t))
				if err != nil || len(whole) != 1 {
					t.Fatal(err)
				}
				f := newFakeSite(t, tc.raw, syntheticLog(t, false, false))
				if baseline {
					f.sources[0].Role = "baseline"
					f.sources[0].Coverage = []string{sum([]byte("first root")), sum([]byte("second root"))}
				}
				s, err := Run(context.Background(), mergeConfig(t, f), io.Discard)
				if err != nil || s.Merged != 1 {
					t.Fatalf("publication: %+v %v", s, err)
				}
				published := unzipForTest(t, f.blobs["/put/raw/read"])
				actual, err := Analyze(context.Background(), bytes.NewReader(published), rules(t))
				if err != nil || len(actual) != 1 {
					t.Fatal(err)
				}
				assertWholeNightEqual(t, whole[0], actual[0])
				if !bytes.Equal(actual[0].Night.Bytes, unzipForTest(t, f.blobs["/put/draft/read"])) {
					t.Fatal("published draft not scored from output bytes")
				}
			})
		}
	}
}

func TestLaterNightOwnsGapAndFileHeader(t *testing.T) {
	first := syntheticLog(t, true, true)
	second := secondNightLog(t, preludePetLog(t))
	second = second[bytes.IndexByte(second, '\n')+1:] // one file header only
	shared := append(append([]byte{}, first...), second...)
	runs, err := Analyze(context.Background(), bytes.NewReader(shared), rules(t))
	if err != nil || len(runs) != 2 {
		t.Fatalf("whole-source setup: %d %v", len(runs), err)
	}
	last := bytes.LastIndex(first, []byte("  ENCOUNTER_END,"))
	endFirst := throughRunEnd(t, first, last+bytes.IndexByte(first[last:], '\n')+1)
	last = bytes.LastIndex(shared, []byte("  ENCOUNTER_END,"))
	endSecond := throughRunEnd(t, shared, last+bytes.IndexByte(shared[last:], '\n')+1)
	header := first[:bytes.IndexByte(first, '\n')+1]
	// The first run's zone exit (its last line) is restored as context after
	// the header: the parser is outside at the later range's start.
	exit := zoneExitLine(t, first, "Synthetic Town")
	if !bytes.HasSuffix(first[:endFirst], exit) {
		t.Fatal("fixture: the first run must end with its zone exit")
	}
	want := bytes.Join([][]byte{header, exit, shared[endFirst:endSecond]}, nil)
	got, after := trimAndAnalyze(t, shared, runs[1])
	if !bytes.Equal(got, want) {
		t.Error("later night must own the entire intervening gap, after a prepended file header and zone exit")
	}
	assertWholeNightEqual(t, runs[1], after)
}
