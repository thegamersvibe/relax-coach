package main

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
)

func TestRaidOfficerAvoidableLinesRendered(t *testing.T) {
	p, err := buildRaidPage(raidPageFixture(), logfmt.ParseReport{}, nil, raidPrepConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	want := "Boiling Water: turned off by officers; 30000 damage excluded."
	changed := 0
	for _, list := range [][]raidPlayerView{p.Ranked, p.Provisional, p.Unscored} {
		for i := range list {
			for j := range list[i].Fights {
				for k := range list[i].Fights[j].Parts {
					part := &list[i].Fights[j].Parts[k]
					if part.Name == "mechanics" {
						part.OfficerAvoidable = []string{want}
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
	if !strings.Contains(html, want) {
		t.Fatal("officer policy explanations never reached the rendered app")
	}
}
