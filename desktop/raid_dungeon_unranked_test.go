package main

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// A dungeon has no ranking, so its card never prints an "Unranked: …" line,
// whatever reason the engine kept on the night (here the low-coverage or
// core reasons of a one-boss run). The same fight in an unlisted raid-size
// zone is a raid and keeps its line.
func TestRaidPageDungeonCardHasNoUnrankedLine(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		zone int64
		kind model.RunKind
	}{
		{"listed-dungeon-zone", 329, model.RunDungeon},
		{"raid-control", 99, model.RunRaid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var parsed logfmt.ParseReport
			var events []model.Event
			for e := range logfmt.Decode(bytes.NewReader(loneTankZoneLog(t, tc.zone, 99)), &parsed) {
				events = append(events, e)
			}
			if parsed.ReadError != nil || len(parsed.Skipped) != 0 {
				t.Fatalf("invalid generated log: read=%v skipped=%v", parsed.ReadError, parsed.Skipped)
			}
			built, err := fights.Build(events, admissionReviewParams(c, true))
			if err != nil || len(built.Runs) != 1 {
				t.Fatalf("runs=%d err=%v", len(built.Runs), err)
			}
			r := built.Runs[0]
			if r.Kind != tc.kind {
				t.Fatalf("fixture: kind=%d", r.Kind)
			}
			// The engine keeps a reason on some row of this run, so the page
			// is what decides whether the line shows.
			night := score.NewNight(r.Kind, r.Fights, nil, c)
			for _, f := range r.Fights {
				night.Fight(f, nil)
			}
			reasons := 0
			for _, s := range night.Result() {
				if s.UnrankedReason != "" {
					reasons++
				}
			}
			if reasons == 0 {
				t.Fatal("fixture: no row carries an unranked reason")
			}
			page, err := buildRaidPage(r, parsed, nil, c)
			if err != nil {
				t.Fatal(err)
			}
			html, err := renderRaidBody(page)
			if err != nil {
				t.Fatal(err)
			}
			rowReasons := 0
			for _, group := range [][]raidPlayerView{page.Ranked, page.Provisional, page.Unscored} {
				for _, p := range group {
					if p.UnrankedReason != "" {
						rowReasons++
					}
				}
			}
			shown := strings.Count(html, "Unranked: ")
			if tc.kind == model.RunDungeon && (rowReasons != 0 || shown != 0) {
				t.Fatalf("dungeon card: %d rows keep a reason, %d \"Unranked:\" lines shown", rowReasons, shown)
			}
			if tc.kind == model.RunRaid && (rowReasons == 0 || shown == 0) {
				t.Fatalf("raid card: %d rows keep a reason, %d \"Unranked:\" lines shown, want them", rowReasons, shown)
			}
		})
	}
}
