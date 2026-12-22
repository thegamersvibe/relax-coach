package cfg_test

import (
	"strings"
	"testing"
)

// Scoring 1.9.0 (1.9.11 tank roles) moves the version so a night file's
// configVersion tells nights scored with tank-family pulls in every night
// role, the any-boss-holder lone-tank check and the coverage rulings from
// 1.8.2 nights; the source states each ruling.
func TestScoringTankFamilyVersionAndProvenance(t *testing.T) {
	t.Parallel()
	s := load(t, seedDir).Scoring
	if s.Version != "1.10.7" { // 1.9.12 bear lookup (1.9.0 -> 1.10.0), off-tank coverage (1.10.2; 1.10.1 is the 1.9.11 merge), 3489 melee unit (1.10.3), lone tank with an outside cell (1.10.4) healer plan (1.10.5), audit integration (1.10.6), PLAN-1107 mechanics (1.10.7)
		t.Fatalf("scoring version = %s, want 1.10.5", s.Version)
	}
	for _, want := range []string{
		"Scoring 1.9.0",
		"a raid boss pull a player tanked counts in his night score whatever his night role",
		"the lone-tank check counts every player who held a boss",
		"Scoring 1.8.3",
		"Scoring 1.10.1",
		"Scoring 1.10.2",
		"W3 tank survival",
		"Scoring 1.10.3",
		"271308",
		"Scoring 1.10.4",
		"outside baseline cell",
	} {
		if !strings.Contains(s.Source, want) {
			t.Errorf("scoring source lacks %q", want)
		}
	}
}
