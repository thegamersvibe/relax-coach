package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Parse the unchanged on-disk fixture once; every caller still owns a detached
// snapshot, so test-local edits cannot leak into another case.
var loadRaidPrepConfig = sync.OnceValues(func() (*cfg.Config, error) {
	return cfg.Load("../rules/raid")
})

func raidPrepConfig(t *testing.T) cfg.Config {
	t.Helper()
	c, err := loadRaidPrepConfig()
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}
func raidPrepFixture(start, end int64, offset int8) model.Fight {
	p := mt.Player("Alia-Stone-PvP-EU")
	boss := mt.Creature("Training Colossus", 42)
	return model.Fight{ID: fmt.Sprint(start), StartMs: start, EndMs: end, DurationMs: model.Some(end - start), Boss: true, Success: model.Some(1), InstanceID: 99, GroupSize: 10, Players: []model.Actor{p}, Roles: map[string]string{p.ID: "tank"}, BossUnits: []string{boss.ID}, Events: []model.Event{{TimeMs: start, OffsetH: offset, Kind: model.Damage, Src: p, Dst: boss, Amount: model.Some(10)}}}
}
func raidPrepStore(stamps []int64, names []string) []byte {
	var reports, windows strings.Builder
	for i, at := range stamps {
		name := names[i]
		key := strings.ToLower(name)
		body := fmt.Sprintf("1\t0.2.0\t%s\tMAGE\t60\t123\tjoin\t%d\tpotion,101,1;food,102,1\t-\t-", name, at)
		fmt.Fprintf(&reports, "[%q]={[1]=%q},", key, body)
		fmt.Fprintf(&windows, "[%d]={[\"openedAt\"]=%d,[\"reports\"]={[%q]={[\"receivedAt\"]=%d,[\"report\"]=1}}},", i+1, at, key, at)
	}
	return []byte(fmt.Sprintf("RelaxRaidDB = {version=1,prep={version=2,nights={{day=20832,reports={%s},windows={%s}}}}}", reports.String(), windows.String()))
}
func TestRaidPrepUTCUnorderedFights(t *testing.T) {
	const hour = int64(time.Hour / time.Millisecond)
	const sec = int64(time.Second / time.Millisecond)
	start := int64(1800000000) * sec
	a := raidPrepFixture(start+3*hour, start+60000+3*hour, 3)
	b := raidPrepFixture(start+2*hour-4*hour, start+2*hour+60000-4*hour, -4)
	a.Events = append(a.Events, model.Event{OffsetH: -8})
	b.Events = append(b.Events, model.Event{OffsetH: 9})
	first := start / sec
	last := (start + 2*hour + 60000) / sec
	data := raidPrepStore([]int64{first}, []string{"Alia-Stone-PvP-EU"})
	for _, fs := range [][]model.Fight{{a, b}, {b, a}} {
		got, err := raidPrepScores(data, fs, nil, raidPrepConfig(t))
		if err != nil || got.WindowStartS != first-2*int64(time.Hour/time.Second) || got.WindowEndS != last || len(got.Reports) != 1 || got.Reports[0].Stamped != first {
			t.Fatalf("order/offset/bounds %+v %v", got, err)
		}
	}
}

func TestRaidPrepRejectsUnusableFights(t *testing.T) {
	c := raidPrepConfig(t)
	valid := raidPrepFixture(1800000000000, 1800000060000, 0)
	missing := valid
	missing.Events = nil
	reversed := valid
	reversed.EndMs = reversed.StartMs - 1
	beforeEpoch := raidPrepFixture(0, 60000, 3)
	for _, tc := range []struct {
		name   string
		fights []model.Fight
	}{{"empty", nil}, {"no offset", []model.Fight{missing}}, {"reversed", []model.Fight{reversed}}, {"negative UTC", []model.Fight{beforeEpoch}}} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() != nil {
					t.Fatal("invalid bounds panicked instead of returning an error")
				}
			}()
			got, err := raidPrepScores(nil, tc.fights, nil, c)
			if err == nil || len(got.Reports) != 0 || len(got.Scores) != 0 {
				t.Fatal("unusable fights must return an error and no result")
			}
		})
	}
}

func TestRaidPrepDiagnosticsDeathsAndPurity(t *testing.T) {
	f := raidPrepFixture(1800000000000, 1800000060000, 0)
	c := raidPrepConfig(t)
	data := []byte(`RelaxRaidDB = {version=1,prep={version=1}}`)
	deaths := []model.Death{mt.DeathOf(f.Players[0], f.ID, f.StartMs, model.CauseAvoidable).Owner(model.OwnerPlayer, f.Players[0].Name).Build()}
	before, _ := json.Marshal([]any{data, f, deaths, c})
	got, err := raidPrepScores(data, []model.Fight{f}, deaths, c)
	if err != nil || len(got.Diagnostics.Warnings) != 1 || len(got.Reports) != 0 || len(got.Scores) != 1 {
		t.Fatal("diagnostics or scores discarded")
	}
	for _, p := range got.Scores[0].Fights[0].Parts {
		if p.Name == "mechanics" && (p.Evidence.Counts["owned_deaths"] != 1 || p.Tenths != model.Some(0)) {
			t.Fatal("deaths did not reach score")
		}
		if p.Name == "preparation" && p.Tenths.Present {
			t.Fatal("invalid store fabricated preparation")
		}
	}
	after, _ := json.Marshal([]any{data, f, deaths, c})
	if string(before) != string(after) {
		t.Fatal("glue changed caller inputs")
	}
}

func TestRaidPrepUTCWindowAndScore(t *testing.T) {
	const sec = int64(time.Second / time.Millisecond)
	const hour = int64(time.Hour / time.Millisecond)
	start := int64(1800000000)*sec + 321
	end := start + 60000
	f := raidPrepFixture(start+3*hour, end+3*hour, 3)
	firstS := start / sec
	lastS := (end + sec - 1) / sec
	left := firstS - 2*int64(time.Hour/time.Second)
	stamps := []int64{left - 1, left, lastS, lastS + 1}
	names := []string{"Before-PvP-EU", "alia-stone-pvp-eu", "Guest-PvP-EU", "After-PvP-EU"}
	got, err := raidPrepScores(raidPrepStore(stamps, names), []model.Fight{f}, nil, raidPrepConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	if got.WindowStartS != left || got.WindowEndS != lastS || len(got.Reports) != 2 || got.Reports[0].Stamped != left || got.Reports[1].Stamped != lastS || got.Diagnostics.Skipped["outside night"] != 2 {
		t.Fatalf("bounds/reports %+v", got)
	}
	if len(got.Unmatched) != 1 || got.Unmatched[0].Name != "Guest-PvP-EU" || len(got.Matched[f.Players[0].Name]) != 1 {
		t.Fatal("MatchPrep not fed actual roster")
	}
	if len(got.Scores) != 1 || len(got.Scores[0].Fights) != 1 {
		t.Fatal("score missing")
	}
	for _, p := range got.Scores[0].Fights[0].Parts {
		if p.Name == "preparation" {
			if !p.Tenths.Present || p.Tenths.V != 1000 || p.Evidence.Counts["prep_stamped_s"] != left || p.Evidence.Counts["fight_end_utc_s"] != end/sec {
				t.Fatalf("clock/score %+v", p)
			}
			return
		}
	}
	t.Fatal("preparation missing")
}

// raidPrepScores is the test-only composition of raidPrep and score.Score the
// glue tests exercise; production scores through raidPageBuilder (night.Fight).
func raidPrepScores(data []byte, fights []model.Fight, deaths []model.Death, c cfg.Config) (raidPrepResult, error) {
	prep, err := raidPrep(data, fights, func(i int) (int8, bool) {
		if len(fights[i].Events) == 0 {
			return 0, false
		}
		return fights[i].Events[0].OffsetH, true
	})
	if err != nil {
		return raidPrepResult{}, err
	}
	prep.Scores = score.Score(fights, deaths, prep.Reports, c)
	return prep, nil
}

// TestRaidPrepStreamedDeathsOffsetAndSave guards the streamed path's own
// lines: deaths must reach scoring, the first event's clock offset must move
// the prep window to UTC, and the save must be matched. The synthetic log is
// written at clock offset +3 with deaths; the prep report sits inside the UTC
// window only when the offset is applied.
func TestRaidPrepStreamedDeathsOffsetAndSave(t *testing.T) {
	t.Parallel() // only reads package state; the tests that swap it are serial and restore it first
	path, _ := syntheticNightFile(t, 6<<20, 60, 0)
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC).Unix() // log wall time 19:00 at +3 = 16:00 UTC
	save := raidPrepStore([]int64{stamp}, []string{"Synthetic11-Example"})
	pages, err := readRaidPagesChecked(t, readFile(t, path), save, c)
	if err != nil || len(pages) != 1 {
		t.Fatalf("pages=%d err=%v", len(pages), err)
	}
	p := pages[0]
	if p.PrepPlayers != 1 {
		t.Fatalf("prep matched %d players, want 1 (clock offset or save lost)", p.PrepPlayers)
	}
	if len(p.Deaths) == 0 {
		t.Fatal("no deaths on the streamed page")
	}
}

// TestRaidPrepStreamedDeathsReachScoring: a player's unresolved death must
// reach the night score on the page builder (night.Fight gets the deaths).
func TestRaidPrepStreamedDeathsReachScoring(t *testing.T) {
	r := raidPageFixture()
	f := r.Fights[0]
	p := f.Players[1]
	boss := f.Events[0].Dst
	hit := model.Event{TimeMs: f.StartMs + 50000, Kind: model.Damage, Stream: model.SwingLanded, Src: boss, Dst: p, Amount: model.Some(100)}
	end := model.Event{TimeMs: hit.TimeMs, Kind: model.UnitDied, DiedFlag: model.Some(0), Dst: p}
	r.Fights[0].Events = append(append([]model.Event{}, f.Events...), hit, end)
	page, err := buildRaidPage(r, logfmt.ParseReport{}, nil, raidPrepConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	var unresolved int64
	for _, group := range [][]raidPlayerView{page.Ranked, page.Provisional, page.Unscored} {
		for _, pl := range group {
			for _, fv := range pl.Fights {
				for _, part := range fv.Parts {
					if part.Name == "mechanics" {
						unresolved += part.Evidence.Counts["unresolved_deaths"]
					}
				}
			}
		}
	}
	if len(page.Deaths) != 1 || unresolved != 1 {
		t.Fatalf("deaths on page=%d, unresolved deaths in scores=%d; want 1 and 1", len(page.Deaths), unresolved)
	}
}
