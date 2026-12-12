package pipeline

import (
	"math/big"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Rogue case (1.9.8): the top rogue's 19 charged carrier splash hits got
// "No concrete fix". A charged carrier splash is a measured,
// player-controllable cause: it is a ranked fix with its points, even when
// the mechanics part lost under one point.
func TestRogueCarrierSplashIsARankedFix(t *testing.T) {
	in := dpsInput(t)
	in.Night.Fights[0].Parts = []model.Part{part("mechanics", 960, counts("measured.avoidable", 1, "points_tenths.avoidable", 960, "carrier_splash_hits", 19))}
	in.Summary.Parts = map[string]*big.Rat{"mechanics": rat(960)}
	in.Deaths = nil
	why, next := ExplainPlayer(in)
	if l := lineOf(why, "Mechanics"); !strings.HasSuffix(l, "19 carrier splash hits") {
		t.Fatalf("mechanics line %q", l)
	}
	want := regexp.MustCompile(`^Keep carrier splash off the raid: 19 carrier splash hits \(−\d+\.\d points on Mechanics\)$`)
	if len(next) == 0 || !want.MatchString(next[0]) {
		t.Fatalf("next %q, want the carrier splash fix first", next)
	}
	for _, l := range append(why, next...) {
		if strings.Contains(l, "No concrete fix") {
			t.Fatalf("placeholder fix %q", l)
		}
	}
}

// Rogue case: a mechanic that exempts tanks never shows on a tank's
// avoidable line or fix, even for hits taken in a pull where he was
// classified otherwise (P45: 3 Wild Slash hits from DPS-classified pulls).
func TestRogueTankExemptHitsNeverOnTankLine(t *testing.T) {
	f := explainFight("b1", false)
	f.EncounterID = 3337
	f.Players = []model.Actor{{ID: "t"}}
	f.Roles = map[string]string{"t": "dps"}
	f.Events = []model.Event{dmg("t", 1250494, "Wild Slash", 5000, 0), dmg("t", 1250494, "Wild Slash", 5000, 0)}
	var tally AvoidTally
	tally.Add(f, testConfig(t))
	if got := tally.Roles["Wild Slash"]; !reflect.DeepEqual(got, []string{"dps", "healer"}) {
		t.Fatalf("Wild Slash roles %q", got)
	}
	in := dpsInput(t)
	in.Summary.Role = "tank"
	for i := range in.Night.Fights {
		in.Night.Fights[i].Role = "tank"
	}
	in.Night.Fights[0].Parts[2] = part("mechanics", 300, counts("owned_deaths", 0, "measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 0, "avoidable_damage", 10000, "avoidable_max_health", 10000))
	in.Summary.Parts["mechanics"] = rat(300)
	in.Deaths = nil
	in.Avoidable = tally.Player["t"]
	in.AvoidRoles = tally.Roles
	in.DamageTaken = 20000
	why, next := ExplainPlayer(in)
	for _, l := range append(why, next...) {
		if strings.Contains(l, "Wild Slash") {
			t.Fatalf("tank-exempt hit on a tank's line %q", l)
		}
	}
}

// E1d is cut from 1.9.8: EXPLAIN reads no E1d data and never prints a
// survival-tool "ready at death" line.
func TestExplainHasNoE1dInput(t *testing.T) {
	if _, ok := reflect.TypeOf(ExplainInput{}).FieldByName("SurvivalReady"); ok {
		t.Fatal("ExplainInput still carries E1d's SurvivalReady")
	}
}
