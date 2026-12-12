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
	if p.Summary == nil || len(p.Summary.WipeCauses) == 0 || len(p.Summary.Usage) != 2 {
		t.Fatalf("raid summary %+v", p.Summary)
	}
	all := append(append(append([]pipeline.PlayerView{}, p.Ranked...), p.Provisional...), p.Unscored...)
	explained := 0
	for _, v := range all {
		if len(v.Why) > 0 {
			explained++
		}
	}
	if explained != len(all) || explained == 0 {
		t.Fatalf("explained %d of %d players", explained, len(all))
	}
	html, err := renderRaidBody(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`id="raid-summary"`, "Raid summary", "What wiped us", "Avoidable abilities", "Consumables used tonight in kills vs wipes: not tracked", "Why this score", "Next raid: fix this", "Output "} {
		if !strings.Contains(html, want) {
			t.Fatalf("page missing %q", want)
		}
	}
}
