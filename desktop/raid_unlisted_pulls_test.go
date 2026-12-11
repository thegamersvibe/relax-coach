package main

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
)

// The Problems card shows the file-wide count of boss pulls left outside
// every run for naming an instance instances.json does not list, and only
// when there is one: a page without such pulls renders as before.
func TestRaidPageUnlistedInstancePulls(t *testing.T) {
	const line = "File-wide boss pulls outside any run naming an instance not in instances.json"
	for _, pulls := range []int64{0, 2} {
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
		case pulls != 0 && !strings.Contains(html, line+" (2): not read as a raid run"):
			t.Fatalf("count %d not shown", pulls)
		}
	}
}
