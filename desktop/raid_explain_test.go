package main

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// EXPLAIN (1.9.8): the raid page shows a raid summary and, per player, "Why
// this score" and "Next raid: fix this", English only, from engine data.
func TestRaidPageExplainSections(t *testing.T) {
	p, err := buildRaidPage(raidPageFixture(), logfmt.ParseReport{}, nil, raidPrepConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	// One kill, no wipe and no labelled hit: nothing to summarise, so no
	// empty summary card.
	if p.Summary != nil {
		t.Fatalf("raid summary %+v", p.Summary)
	}
	all := append(append(append([]pipeline.PlayerView{}, p.Ranked...), p.Provisional...), p.Unscored...)
	explained := 0
	for _, v := range all {
		if len(v.Why) > 0 {
			explained++
		}
	}
	scored := 0
	for _, v := range all {
		if v.Role != "" && v.NightReason == "" {
			scored++
		}
	}
	if explained == 0 || scored == 0 { // a player with no log fact gets no line (factcheck rule 1)
		t.Fatalf("explained %d of %d players", explained, len(all))
	}
	html, err := renderRaidBody(p)
	if err != nil {
		t.Fatal(err)
	}
	withSummary := p
	withSummary.Summary = &pipeline.RaidSummaryView{WipeCauses: []string{"Wipe 1 · Training Colossus · 1:00: first death P1 at 0:30"}}
	summary, err := renderRaidBody(withSummary)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`id="raid-summary"`, "Raid summary", "First deaths: wipe timeline", "first death P1 at 0:30"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary card missing %q", want)
		}
	}
	for _, want := range []string{"Why this score", "Output "} {
		if !strings.Contains(html, want) {
			t.Fatalf("page missing %q", want)
		}
	}
	// Owner ruling: no filler line is rendered in the summary or a "why" or
	// "next raid" list.
	for _, drop := range []string{"Consumables used tonight", "not tracked", "No concrete fix", "Nothing measured to fix", "no part comparison", "Utility: not built", "(unknown)", "no first death recorded", "Nothing to explain", "with it ready", "boss melee swing"} {
		if strings.Contains(html, drop) {
			t.Fatalf("page shows filler %q", drop)
		}
	}
}
