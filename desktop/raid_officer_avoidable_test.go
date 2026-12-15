package main

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
)

// Each mechanics part shows every per-ability officer line, and the bounded
// summary in Evidence.Text (distinct from the lines, as the scorer writes it)
// only when there are no lines. buiden review (non-blocking): with one line
// equal to the summary, the old template passed too.
func TestRaidOfficerAvoidableLinesRendered(t *testing.T) {
	p, err := buildRaidPage(raidPageFixture(), logfmt.ParseReport{}, nil, raidPrepConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	lines := []string{
		"Boiling Water: turned off by officers; 30000 damage excluded.",
		"Rotting Spit: weight 0.5 set by officers; 15000 damage weighted.",
	}
	const summary = "Officer avoidable summary (bounded): two abilities changed."
	changed := 0
	for _, list := range [][]raidPlayerView{p.Ranked, p.Provisional, p.Unscored} {
		for i := range list {
			for j := range list[i].Fights {
				for k := range list[i].Fights[j].Parts {
					part := &list[i].Fights[j].Parts[k]
					if part.Name == "mechanics" {
						part.OfficerAvoidable = append([]string(nil), lines...)
						part.Evidence.Text = summary
						changed++
					}
				}
			}
		}
	}
	if changed == 0 {
		t.Fatal("fixture lacks mechanics parts")
	}
	html, err := renderRaidBody(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range lines {
		if got := strings.Count(html, "<p>"+want+"</p>"); got != changed {
			t.Errorf("%q rendered %d times, want once per mechanics part (%d)", want, got, changed)
		}
	}
	if got := strings.Count(html, summary); got != 0 {
		t.Errorf("summary rendered %d times beside the per-ability lines, want 0", got)
	}
}
