package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// readRaidPagesOnePass is the 1.9.2 read: every fight keeps its events until
// the whole log is read. It is the reference the streamed read must equal.
func readRaidPagesOnePass(raw io.Reader, save []byte, c cfg.Config) ([]raidPageModel, error) {
	var parsed logfmt.ParseReport
	params := raidFightParams(c)
	params.DetailsFor = func(model.Fight) bool { return true }
	result, err := fights.Read(raw, func(r io.Reader, emit func(model.Event)) error {
		for e := range logfmt.Decode(r, &parsed) {
			emit(e)
		}
		return parsed.ReadError
	}, params)
	if err != nil {
		return nil, err
	}
	pages := []raidPageModel{}
	for _, run := range result.Runs {
		page, err := buildRaidPageWithOfficer(run, parsed, save, c, "")
		if err != nil {
			return nil, err
		}
		page.OutsideRuns = result.PlayerDeathsOutsideRuns
		page.MissingPulls = result.PlayerDeathsInRunsWithoutFight
		page.UnlistedInstancePulls = result.UnlistedInstancePulls
		pages = append(pages, page)
	}
	return pages, nil
}

// readRaidPagesChecked reads raw the streamed way and fails t unless the pages,
// as JSON and as rendered HTML, are byte-identical to the one-pass read's.
func readRaidPagesChecked(t testing.TB, raw []byte, save []byte, c cfg.Config) ([]raidPageModel, error) {
	t.Helper()
	got, err := readRaidPages(bytes.NewReader(raw), save, c)
	want, wantErr := readRaidPagesOnePass(bytes.NewReader(raw), save, c)
	if (err == nil) != (wantErr == nil) || (err != nil && err.Error() != wantErr.Error()) {
		t.Fatalf("streamed error %v, one-pass error %v", err, wantErr)
	}
	if err != nil {
		return got, err
	}
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Fatalf("streamed pages differ from one-pass pages:\nstream   %.2000s\none-pass %.2000s", gotJSON, wantJSON)
	}
	for i := range got {
		gotHTML, gerr := renderRaidBody(got[i])
		wantHTML, werr := renderRaidBody(want[i])
		if gotHTML != wantHTML || (gerr == nil) != (werr == nil) {
			t.Fatalf("page %d renders differently (stream err %v, one-pass err %v)", i, gerr, werr)
		}
	}
	return got, nil
}

// raidPagesMatchOnePass compares without printing, for private logs.
func raidPagesMatchOnePass(t *testing.T, path string, got []raidPageModel) bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal("private input unreadable")
	}
	defer f.Close()
	want, err := readRaidPagesOnePass(f, nil, raidPrepConfig(t))
	if err != nil {
		return false
	}
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	return bytes.Equal(gotJSON, wantJSON)
}

func readFile(t testing.TB, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRaidStreamMatchesOnePassOnSyntheticNight(t *testing.T) {
	t.Parallel() // only reads package state; the tests that swap it are serial and restore it first
	path, n := syntheticNightFile(t, 12<<20, 60, 0)
	raw := readFile(t, path)
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	pages, err := readRaidPagesChecked(t, raw, nil, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 {
		t.Fatalf("synthetic night gave %d pages", len(pages))
	}
	p := pages[0]
	// Guard the generator: a night that scores nothing proves nothing.
	if p.Bosses < 10 || p.Kills == 0 || p.WipePulls == 0 || p.Trash == 0 || p.Players != 40 || len(p.Deaths) == 0 || len(p.Ranked) == 0 {
		t.Fatalf("synthetic night too thin: %d MiB bosses=%d kills=%d wipes=%d trash=%d players=%d deaths=%d ranked=%d", n>>20, p.Bosses, p.Kills, p.WipePulls, p.Trash, p.Players, len(p.Deaths), len(p.Ranked))
	}
}
