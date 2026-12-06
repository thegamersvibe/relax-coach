package main

import (
	"encoding/json"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"testing"
)

func TestRaidPrepClassReachesNight(t *testing.T) {
	r := raidPageFixture()
	f := r.Fights[0]
	a := f.Players[0]
	r.ClassCasts = map[string][]string{a.ID: {"WARRIOR"}}
	save := raidPrepStore([]int64{f.StartMs / 1000}, []string{a.Name})
	page, err := buildRaidPage(r, logfmt.ParseReport{}, save, identityConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	if page.ClassDisagreements != 1 {
		t.Fatalf("disagreements=%d", page.ClassDisagreements)
	}
	var doc struct {
		Players map[string]struct{ Class *string }
	}
	if err := json.Unmarshal(page.NightFile.Bytes, &doc); err != nil {
		t.Fatalf("night: %v (%s)", err, page.NightFileError)
	}
	if got := doc.Players[a.Name].Class; got == nil || *got != "MAGE" {
		t.Fatalf("prep class not published: %v", got)
	}
}
