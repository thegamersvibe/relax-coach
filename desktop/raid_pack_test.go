package main

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

func raidPackLog(t *testing.T) []byte {
	raw := raidBossBoundaryLog(t, true, true, false, 1)
	for _, line := range bytes.Split(raw, []byte("\r\n")) {
		if bytes.Contains(line, []byte("SWING_DAMAGE_LANDED")) {
			later := bytes.Replace(line, []byte("20:00:00."), []byte("20:00:01."), 1)
			if bytes.Equal(later, line) {
				t.Fatal("fixture clock not found")
			}
			pair := append(append(append([]byte(nil), line...), '\r', '\n'), later...)
			return bytes.Replace(raw, line, pair, 1)
		}
	}
	t.Fatal("fixture damage absent")
	return nil
}

type countedRaidReader struct {
	*bytes.Reader
	read int
}

func (r *countedRaidReader) Read(b []byte) (int, error) {
	n, e := r.Reader.Read(b)
	r.read += n
	return n, e
}
func TestRaidPackUsesScoringParseAndWriterBytes(t *testing.T) {
	c := raidPrepConfig(t)
	raw := raidPackLog(t)
	reader := &countedRaidReader{Reader: bytes.NewReader(raw)}
	pages, err := readRaidPagesSelected(reader, nil, c, "", -1, true)
	if err != nil || len(pages) != 1 {
		t.Fatal(err)
	}
	p := pages[0]
	if len(p.BrowsePacks) != 2 || p.BrowseError != "" {
		t.Fatalf("missing packs: %d %s", len(p.BrowsePacks), p.BrowseError)
	}
	if reader.read != 2*len(raw) {
		t.Fatalf("extra raw parse: read=%d bytes=%d", reader.read, len(raw))
	}
	var parsed logfmt.ParseReport
	params := raidFightParams(c)
	params.DetailsFor = func(model.Fight) bool { return true }
	full, err := fights.Read(bytes.NewReader(raw), func(r io.Reader, emit func(model.Event)) error {
		for e := range logfmt.Decode(r, &parsed) {
			emit(e)
		}
		return parsed.ReadError
	}, params)
	if err != nil {
		t.Fatal(err)
	}
	run := full.Runs[0]
	b := newRaidPageBuilder(run, func(i int) (int8, bool) { return run.Fights[i].Events[0].OffsetH, true }, nil, c)
	for _, f := range run.Fights {
		if err = b.fight(f, run.EndMs); err != nil {
			t.Fatal(err)
		}
	}
	original, err := b.page(run, parsed, "")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original.NightFile.Bytes, p.NightFile.Bytes) {
		t.Fatal("pack building changed night")
	}
	for _, got := range p.BrowsePacks {
		var m struct{ FormatVersion int }
		_ = json.Unmarshal(got.Manifest, &m)
		want, err := raidBrowseExtras.Encode(browse.Input{Config: c, IncludeSpecs: result.SpecsReaderReady, IncludeCoverageDetail: result.CoverageDetailReady, Result: b.resultInput(run), NightFile: p.NightFile, Engine: Version, AdvancedLogging: run.Advanced, DeathWindowMs: c.Scoring.Death.WindowMs, FormatVersion: m.FormatVersion})
		if err != nil || !bytes.Equal(got.Manifest, want.ManifestJSON) || len(got.Parts) != len(want.Parts) {
			t.Fatal("writer manifest differs", err)
		}
		for i, part := range got.Parts {
			if part.Path != want.Parts[i].Path || !bytes.Equal(part.Gzip, want.Parts[i].Gzip) {
				t.Fatal("uploaded bytes differ from browse writer")
			}
		}
	}
}
