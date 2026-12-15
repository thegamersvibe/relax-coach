package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/prepread"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// appExcerpt is the app's excerpt for the synthetic log: its scope from the
// find pass, a save with a report for SampleA inside the run, one outside it
// and an outsider, all invented.
func appExcerpt(t *testing.T, raw []byte) []byte {
	t.Helper()
	refs, err := pipeline.NightIDs(bytes.NewReader(raw), rules(t), pipeline.Options{})
	if err != nil || len(refs) != 1 {
		t.Fatalf("refs %v %v", refs, err)
	}
	runs, _, err := pipeline.PrepScope(bytes.NewReader(raw), rules(t), pipeline.Options{}, []string{refs[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC).Unix()
	body := func(name string, clock int64, stock string) string {
		return strconv.Quote(strings.Join([]string{"1", "0.2.0", name, "MAGE", "60", "143", "ready", strconv.FormatInt(clock, 10), stock, "-", "-"}, "\t"))
	}
	ts := strconv.FormatInt
	save := "RelaxRaidDB = {version=1,ranks={canary=\"CANARY\"},prep={version=2,nights={{day=" + ts((at+43200)/86400, 10) +
		",windows={{openedAt=" + ts(at-60, 10) + ",reports={[\"samplea-testrealm\"]={receivedAt=" + ts(at-60, 10) + ",report=1},[\"outsider-testrealm\"]={receivedAt=" + ts(at-60, 10) + ",report=1}}}," +
		"{openedAt=" + ts(at-90000, 10) + ",reports={[\"samplea-testrealm\"]={receivedAt=" + ts(at-90000, 10) + ",report=2}}}}," +
		"reports={[\"samplea-testrealm\"]={" + body("SampleA-TestRealm", at-60, "flask,13512,1;potion,13444,5") + "," + body("SampleA-TestRealm", at-90000, "flask,13512,9") + "}," +
		"[\"outsider-testrealm\"]={" + body("Outsider-TestRealm", at-60, "flask,13512,1") + "}}}}}}\n"
	out, rep := prepread.Excerpt([]byte(save), runs)
	if out == nil || rep.Bodies != 1 || bytes.Contains(out, []byte("Outsider")) || bytes.Contains(out, []byte("13512,9")) {
		t.Fatalf("app excerpt %+v\n%s", rep, out)
	}
	return out
}

// The app's manifest prep descriptor, as JSON, is the worker's PrepObject with
// the same values; the app's frozen gzip object, issued by score/source, is
// accepted and reaches the pipeline as the exact excerpt the app built.
func TestAppPrepExcerptRoundTripThroughWorker(t *testing.T) {
	full := syntheticLog(t, true, false)
	excerpt := appExcerpt(t, full)
	dir := t.TempDir()
	d, err := upload.FreezePrep(dir, excerpt)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := os.ReadFile(filepath.Join(dir, "prep", d.SHA256+".gz"))
	if err != nil {
		t.Fatal(err)
	}
	// A real manifest for this log, carried by the app's Manifest type.
	f := newFakeSite(t, full)
	base, _ := json.Marshal(f.sources[0].Manifest)
	var app upload.Manifest
	if err := json.Unmarshal(base, &app); err != nil {
		t.Fatal(err)
	}
	plain, _ := json.Marshal(app)
	app.Prep = d
	wire, _ := json.Marshal(app)
	var m Manifest
	if err := json.Unmarshal(wire, &m); err != nil || m.Prep == nil {
		t.Fatalf("worker manifest: %v %s", err, wire)
	}
	if m.RawHash != f.sources[0].Manifest.RawHash || m.PartCount != f.sources[0].Manifest.PartCount {
		t.Fatalf("worker manifest %+v", m)
	}
	if m.Prep.SHA256 != d.SHA256 || m.Prep.Bytes != d.Bytes || m.Prep.RawBytes != d.RawBytes || m.Prep.Bytes > prepMaxBytes || m.Prep.RawBytes > prepMaxBytes || upload.PrepMaxBytes != prepMaxBytes {
		t.Fatalf("descriptor %+v -> worker %+v", d, m.Prep)
	}
	// Without prep the app manifest carries no prep key and the worker reads nil.
	var none Manifest
	if bytes.Contains(plain, []byte(`"prep"`)) || json.Unmarshal(plain, &none) != nil || none.Prep != nil {
		t.Fatalf("absent prep: %s", plain)
	}

	defer func(b func(io.ReadSeeker, []byte, cfg.Config, pipeline.Options) ([]pipeline.Night, error)) {
		buildNights = b
	}(buildNights)
	var got [][]byte
	real := buildNights
	buildNights = func(r io.ReadSeeker, prep []byte, c cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
		got = append(got, prep)
		return real(r, prep, c, o)
	}
	z := withScore(f, 1)
	z.stored, z.prep, z.prepGz = storedNight(t, full), excerpt, gz
	c := scoreConfig(t, f, ScoreShadow)
	if _, e := Run(context.Background(), c, io.Discard); e != nil {
		t.Fatal(e)
	}
	if len(got) != 1 || !bytes.Equal(got[0], excerpt) {
		t.Fatalf("pipeline got %q", got)
	}
	diff, raw := readShadow(t, c, f.night)
	if diff["prep"] != true || len(z.results) != 1 || z.results[0]["outcome"] != "done" {
		t.Fatalf("shadow %s %v", raw, z.results)
	}
	// The scored prep is measured from the excerpt: the same night scored
	// by the worker without prep differs, with the excerpt it is the
	// pipeline's own night for those bytes.
	shadowNight := func(c Config) []byte {
		gz, err := os.ReadFile(filepath.Join(c.StateDir, "shadow", f.night, "night.json.gz"))
		if err != nil {
			t.Fatal(err)
		}
		zr, err := gzip.NewReader(bytes.NewReader(gz))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(zr)
		return b
	}
	withPrep := shadowNight(c)
	f2 := newFakeSite(t, full)
	z2 := withScore(f2, 1)
	z2.stored = storedNight(t, full)
	c2 := scoreConfig(t, f2, ScoreShadow)
	if _, e := Run(context.Background(), c2, io.Discard); e != nil {
		t.Fatal(e)
	}
	if bytes.Equal(withPrep, shadowNight(c2)) {
		t.Fatal("the excerpt did not change the scored night")
	}
}
