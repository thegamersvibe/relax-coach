package main

import (
	"html"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// 1.9.12 r3: the player table row and the player card show the all-unclear
// no-rank text exactly, with no "Unranked:" line for that player.
func TestRaidPageNoRankFormUnclear(t *testing.T) {
	const text = "No rank: output couldn't be scored on any pull (form unclear)"
	row := pipeline.PlayerView{Key: 3, Name: "Alia-PvP-EU", Role: "dps", Score: "61.0", Coverage: 61, NoRank: text}
	body, err := renderRaidBody(raidPageModel{Provisional: []pipeline.PlayerView{row}})
	if err != nil {
		t.Fatal(err)
	}
	plain := html.UnescapeString(body)
	if n := strings.Count(plain, text); n != 2 {
		t.Fatalf("all-unclear text shown %d times, want table row and card (2)", n)
	}
	if strings.Contains(plain, "Unranked:") {
		t.Fatal("all-unclear player also shows an Unranked line")
	}
}
