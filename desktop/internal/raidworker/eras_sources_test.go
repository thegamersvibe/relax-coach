package raidworker

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// earlyLog is raw with one cast 800 ms before its pull: a logger who was
// already recording when the raid buffed.
func earlyLog(t *testing.T, raw []byte) []byte {
	t.Helper()
	p := model.Actor{ID: "Player-8888-0000AB02", Name: "AbsorbswitchB-Example", Flags: 0x514}
	cast := append(append(fixture.Actor(p), fixture.Actor(p)...), "17", fixture.Text("Synthetic Shield"), "0x2")
	var line bytes.Buffer
	if err := fixture.Write(&line, time.Date(2026, 1, 2, 20, 0, 0, 200e6, time.UTC), 4, "SPELL_CAST_SUCCESS", cast...); err != nil {
		t.Fatal(err)
	}
	pull := bytes.Index(raw, []byte("ENCOUNTER_START"))
	if pull < 0 {
		t.Fatal("fixture: no pull")
	}
	pull = bytes.LastIndexByte(raw[:pull], '\n') + 1
	return bytes.Join([][]byte{raw[:pull], line.Bytes(), raw[pull:]}, nil)
}

// builtFrom runs buildNight and the page builder over the logs in this order
// and returns the published night and the version it was compared with.
func builtFrom(t *testing.T, c cfg.Config, baseline []byte, inputs ...[]byte) ([]byte, string) {
	t.Helper()
	blobs := map[string][]byte{}
	var sources []Source
	id := ""
	add := func(role string, raw []byte) {
		runs, err := Analyze(context.Background(), bytes.NewReader(raw), c)
		if err != nil || len(runs) != 1 || id != "" && runs[0].NightID != id {
			t.Fatalf("fixture: runs=%d err=%v", len(runs), err)
		}
		id = runs[0].NightID
		m, z := fixtureManifest(raw)
		m.NightIDs = []string{id}
		path := "/" + m.RawHash
		blobs[path] = z[0]
		sources = append(sources, Source{Role: role, Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: path, SignedURL: "https://synthetic.invalid" + path}}})
	}
	if baseline != nil {
		add("baseline", baseline)
	}
	for _, raw := range inputs {
		add("input", raw)
	}
	cl := &client{timeout: time.Minute, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b := blobs[r.URL.Path]
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b)), Request: r}, nil
	})}}
	issued, dir := originals{Sources: sources}, t.TempDir()
	b, err := cl.buildNight(context.Background(), Config{}, c, dir, id, issued, func() (originals, error) { return issued, nil }, len(sources), &Summary{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.reports) != len(sources) {
		t.Fatalf("%d reports for %d sources", len(b.reports), len(sources))
	}
	_, night, err := pipelineBuild(context.Background(), Config{}, b.rules, dir, b.output, b.best, nil)
	if err != nil {
		t.Fatal(err)
	}
	return night, b.best.baseline
}

// The first boss pull picks the file, not the first recorded line: a logger
// who recorded earlier gives the same file, alone or merged, in any order.
func TestEraPickedByFirstPull(t *testing.T) {
	c := eraConfig(t, eraRows(t))
	raw := workerAbsorbLog(t, c, 0)
	early := shiftedLog(t, earlyLog(t, raw), -500*time.Millisecond) // cast 15:59:59.7Z, pull 16:00:00.5Z
	late := shiftedLog(t, raw, -500*time.Millisecond)
	for name, night := range map[string][]byte{"early": early, "late": late} {
		runs, err := Analyze(context.Background(), bytes.NewReader(night), c)
		if err != nil || len(runs) != 1 {
			t.Fatalf("%s: runs=%d err=%v", name, len(runs), err)
		}
		wantEra(t, runs[0].Night.Bytes, eraSecond, 1)
		wantEra(t, appNight(t, night, c), eraSecond, 1)
	}
	for name, order := range map[string][][]byte{"early": {early}, "late": {late}, "early_late": {early, late}, "late_early": {late, early}} {
		t.Run(name, func(t *testing.T) {
			night, version := builtFrom(t, c, nil, order...)
			wantEra(t, night, eraSecond, 1)
			if version != "2026-02-09.2" {
				t.Fatalf("version %q", version)
			}
		})
	}
}

// Two loggers whose clocks put the first pull on two sides of a change: the
// earlier start decides for the whole night, in any order, whichever source
// is the reference and also over an earlier merge; the night is not refused.
func TestEraSourcesDisagreeEarliestDecides(t *testing.T) {
	c := eraConfig(t, eraRows(t))
	raw := workerAbsorbLog(t, c, 0)
	first := shiftedLog(t, raw, -1500*time.Millisecond) // pull 15:59:59.5Z
	second := shiftedLog(t, raw, -500*time.Millisecond) // pull 16:00:00.5Z
	third := shiftedLog(t, raw, -400*time.Millisecond)  // pull 16:00:00.6Z
	for name, tc := range map[string]struct {
		baseline []byte
		inputs   [][]byte
	}{
		"first_second":          {nil, [][]byte{first, second}},
		"second_first":          {nil, [][]byte{second, first}},
		"third_is_earliest":     {nil, [][]byte{second, third, first}},
		"earliest_in_between":   {nil, [][]byte{second, first, third}},
		"over_a_later_merge":    {second, [][]byte{first}},
		"over_an_earlier_merge": {first, [][]byte{second}},
	} {
		t.Run(name, func(t *testing.T) {
			night, version := builtFrom(t, c, tc.baseline, tc.inputs...)
			wantEra(t, night, eraFirst, 1)
			if version != "2026-02-01.1" {
				t.Fatalf("version %q", version)
			}
		})
	}
	a, _ := builtFrom(t, c, nil, first, second)
	b, _ := builtFrom(t, c, nil, second, first)
	if !bytes.Equal(a, b) {
		t.Fatal("the upload order changed the night")
	}
}

// The whole merge and the whole score job publish that night: the page
// builder gets the row the sources settled on, not the trimmed log's own.
func TestEraSourcesDisagreePublished(t *testing.T) {
	dir := eraRulesDir(t, eraRows(t))
	raw := workerAbsorbLog(t, rules(t), 0)
	f := newFakeSite(t, shiftedLog(t, raw, -500*time.Millisecond), shiftedLog(t, raw, -1500*time.Millisecond))
	c := configFor(t, f.server.URL)
	c.RulesDir = dir
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 1 {
		t.Fatalf("err=%v merged=%d %+v", err, s.Merged, s)
	}
	wantEra(t, f.workerNight(t), eraFirst, 1)
	if _, err := os.Stat(filepath.Join(dir, "eras", "index.json")); err != nil {
		t.Fatal(err)
	}
}
