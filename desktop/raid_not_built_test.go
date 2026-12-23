package main

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"strings"
	"testing"
)

func TestRaidCardListsNotBuiltAndLoneTankReason(t *testing.T) {
	p, err := buildRaidPage(raidPageFixture(), logfmt.ParseReport{}, nil, raidPrepConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	html, err := renderRaidBody(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Not included in the night score: utility", "no second tank to compare with", "not measured"} {
		if !strings.Contains(html, text) {
			t.Fatalf("card missing %q", text)
		}
	}
	for _, rows := range [][]raidPlayerView{p.Ranked, p.Provisional} {
		for _, row := range rows {
			for _, f := range row.Fights {
				for _, part := range f.Parts {
					if part.Name == "utility" && (part.Score != "not measured" || part.Weight != "excluded") { // COMPILED D30b
						t.Fatal("fight table silently retains excluded utility weight")
					}
					if part.Name == "preparation" && part.Score != "not measured" {
						t.Fatal("unavailable preparation is not unbuilt")
					}
				}
			}
			for _, part := range row.NightParts {
				if part.Name == "Utility" && (part.Score != "not measured" || part.Weight != "excluded") { // COMPILED D30b
					t.Fatal("night table omitted not-built state")
				}
			}
		}
	}
}
