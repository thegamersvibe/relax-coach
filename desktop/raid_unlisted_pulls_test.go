package main

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
)

// The Problems card shows the file-wide count of boss pulls left outside
// every run for naming an instance instances.json does not list, and only
// when there is one: a page without such pulls renders as before. The
// wording says "possibly": a world boss naming its map id with a difficulty
// is counted too, so the line can show for plain world-boss kills.
func TestRaidPageUnlistedInstancePulls(t *testing.T) {
	const line = "outside any listed instance (possibly a raid not in instances.json)."
	want := map[int64]string{1: "1 boss pull " + line, 2: "2 boss pulls " + line}
	for _, pulls := range []int64{0, 1, 2} {
		p, err := buildRaidPage(raidPageFixture(), logfmt.ParseReport{}, nil, raidPrepConfig(t))
		if err != nil {
			t.Fatal(err)
		}
		before, err := renderRaidBody(p)
		if err != nil {
			t.Fatal(err)
		}
		p.UnlistedInstancePulls = pulls
		html, err := renderRaidBody(p)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case pulls == 0 && html != before:
			t.Fatal("a zero count changed the page")
		case pulls == 0 && strings.Contains(html, line):
			t.Fatal("a zero count is shown")
		case pulls != 0 && !strings.Contains(html, "<p>"+want[pulls]+"</p>"):
			t.Fatalf("count %d not shown as %q", pulls, want[pulls])
		}
	}
}
