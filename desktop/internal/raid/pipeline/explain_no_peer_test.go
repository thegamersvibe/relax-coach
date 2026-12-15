package pipeline

import (
	"math/big"
	"regexp"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// noPeerLine is the 1.9.11 C2 card line: the parts actually not applicable
// on a pull (no same-role peer to compare with), role-aware, fact only.
var noPeerLine = regexp.MustCompile(`^(Output and activity|Output|Activity) not scored: no other (tank|healer|dps) on this pull to compare with$`)

// noPeerInput is a night of three counted boss kills for role: pulls f1 and
// f3 carry the no-peer marker on the given parts, f2 had a same-role peer.
func noPeerInput(t *testing.T, role string, parts ...string) ExplainInput {
	in := ExplainInput{Fights: map[string]model.Fight{}, Config: testConfig(t), RunKind: model.RunRaid}
	for _, id := range []string{"f1", "f2", "f3"} {
		in.Fights[id] = explainFight(id, true)
		fs := model.FightScore{FightID: id, PlayerID: "p", Role: role, Tenths: model.Some(1000), Coverage: 100}
		for _, name := range []string{"output", "activity"} {
			p := part(name, 1000, counts("baseline_players", 2))
			if id != "f2" && slices.Contains(parts, name) {
				p = model.Part{Name: name, Evidence: model.Evidence{Counts: counts("baseline_players", 1, "no_role_peer", 1)}}
			}
			fs.Parts = append(fs.Parts, p)
		}
		fs.Parts = append(fs.Parts, part("mechanics", 1000, counts("owned_deaths", 0, "measured.deaths", 1, "points_tenths.deaths", 1000)))
		in.Night.Fights = append(in.Night.Fights, fs)
	}
	in.Night.PlayerID, in.Night.Tenths, in.Night.Coverage = "p", model.Some(1000), 100
	in.Summary = score.NightSummary{Role: role, Parts: map[string]*big.Rat{"output": rat(1000), "activity": rat(1000), "mechanics": rat(1000)}}
	return in
}

// C2 (1.9.11, test 29): the exact card line, one per affected pull, naming
// only the parts actually not applicable, with the pull's role; absent when
// a peer exists.
func TestExplain_NoPeerLabel(t *testing.T) {
	for _, tc := range []struct {
		role  string
		parts []string
		want  string
	}{
		{"tank", []string{"output", "activity"}, "Output and activity not scored: no other tank on this pull to compare with"},
		{"healer", []string{"activity"}, "Activity not scored: no other healer on this pull to compare with"},
		{"tank", []string{"activity"}, "Activity not scored: no other tank on this pull to compare with"},
	} {
		why, _ := ExplainPlayer(noPeerInput(t, tc.role, tc.parts...))
		if !slices.Equal(why, []string{tc.want, tc.want}) {
			t.Fatalf("%s %v: why = %q, want the line once for each of the 2 lone pulls", tc.role, tc.parts, why)
		}
	}
	if why, _ := ExplainPlayer(noPeerInput(t, "tank")); len(why) != 0 {
		t.Fatalf("peers on every pull: why = %q", why)
	}
}
