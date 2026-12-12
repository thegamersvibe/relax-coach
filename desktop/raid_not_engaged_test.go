package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Scoring 1.8.0 (E4): a boss wipe fewer than half the players engaged in is
// left out of the scores and listed on the raid page as "not engaged", with
// its observed and present counts, never shown as "(unmeasured)".
func TestRaidNightNotEngagedPullsListed(t *testing.T) {
	r := raidPageFixture()
	kill := r.Fights[0]
	empty := kill
	empty.ID = strings.Repeat("e", 64)
	empty.StartMs, empty.EndMs = kill.EndMs+60000, kill.EndMs+65100
	empty.DurationMs = model.Some(5100)
	empty.Success = model.Some(0)
	empty.Events = nil
	for _, e := range kill.Events {
		if e.Src.ID == kill.Players[0].ID {
			e.TimeMs += empty.StartMs - kill.StartMs
			empty.Events = append(empty.Events, e)
		}
	}
	r.Fights = append(r.Fights, empty)
	r.EndMs = empty.EndMs
	p, err := buildRaidPage(r, logfmt.ParseReport{}, nil, raidPrepConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.NotEngaged) != 1 || p.NotEngaged[0].Observed != 1 || p.NotEngaged[0].Present != len(kill.Players) || p.NotEngaged[0].Duration != "5.1s" {
		t.Fatalf("not engaged %+v", p.NotEngaged)
	}
	for _, v := range append(append(p.Ranked, p.Provisional...), p.Unscored...) {
		for _, f := range v.Fights {
			if f.Outcome == "wipe" {
				t.Fatalf("dropped wipe still in a player's fights: %+v", f)
			}
		}
	}
	html, err := renderRaidBody(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`id="raid-not-engaged"`, "Not engaged (1)", "Training Colossus", "5.1s", fmt.Sprintf("1 of %d players acted", len(kill.Players)), "left out of the scores"} {
		if !strings.Contains(html, want) {
			t.Fatalf("page missing %q", want)
		}
	}
}
