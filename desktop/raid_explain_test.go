package main

import (
	"os"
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
	// The fixture's only fight is a kill: no wipes line, and a part's night
	// comparison is never a Why line (ruling on factcheck2). The only facts
	// are the lone tank's no-peer line (1.9.11 C2), which the night card words
	// as "on some pulls" (COMPILED D22).
	for _, v := range all {
		for _, l := range v.Why {
			if !strings.HasPrefix(l, "Wipes: ") && !strings.HasPrefix(l, "Pull ") && l != "Output and activity not scored: no other tank on some pulls to compare with" {
				t.Fatalf("%s: Why line %q", v.Name, l)
			}
		}
	}
	scored := 0
	for _, v := range all {
		if v.Role != "" && v.NightReason == "" {
			scored++
		}
	}
	if scored == 0 {
		t.Fatalf("scored 0 of %d players", len(all))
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
	// Owner ruling: no filler line is rendered in the summary or a "why" or
	// "next raid" list.
	for _, drop := range []string{"Consumables used tonight", "not tracked", "No concrete fix", "Nothing measured to fix", "no part comparison", "Utility: not built", "(unknown)", "no first death recorded", "Nothing to explain", "with it ready", "boss melee swing", "Night diagnostic", "pooled over"} {
		if strings.Contains(html, drop) {
			t.Fatalf("page shows filler %q", drop)
		}
	}
}

// #185: the summary, Why and Next strings carry player and spell names, so
// they go through the same invisible/bidi character filter as a name. The
// page written here also gives the UI test a night with each section filled.
func TestRaidExplainStringsDropInvisibleCharacters(t *testing.T) {
	p, err := buildRaidPage(raidPageFixture(), logfmt.ParseReport{}, nil, raidPrepConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Ranked) == 0 {
		t.Fatal("no ranked player")
	}
	p.Summary = &pipeline.RaidSummaryView{WipeCauses: []string{"Wipe 1 · Training Colossus · 1:00: first death P\u202e1 at 0:30"}, Avoidable: []string{"Boiling\u200b Water: 2 hits, 4000 damage"}}
	p.Ranked[0].Why = []string{"Wipes: 1 of 2 counted boss fights were wipes (1 at 1 of a kill\u2066; before the coverage factor)"}
	p.Ranked[0].Next = []string{"Move out of Boiling\u200f Water: 2 hits (a cause of the −3.0 points on Mechanics)"}
	html, err := renderRaidBody(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{"\u202e", "\u200b", "\u2066", "\u200f"} {
		if strings.Contains(html, r) {
			t.Fatalf("page keeps %U", []rune(r)[0])
		}
	}
	for _, want := range []string{"first death P1 at 0:30", "Boiling Water: 2 hits", "(1 at 1 of a kill; before", "Move out of Boiling Water"} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if out := os.Getenv("NATIVE_HTML_OUT"); out != "" {
		if err := os.WriteFile(out+".raid-explain", []byte(html), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
