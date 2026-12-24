package pipeline

import (
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

const offTankWhy = "Output and Activity not scored on 1 boss pull: no fair tank number to compare with"

// offTankInput is a dps night of three counted boss kills; the pulls in
// offTank carry the offTank flag with output and activity not built.
func offTankInput(t *testing.T, offTank ...string) ExplainInput {
	in := ExplainInput{Fights: map[string]model.Fight{}, Config: testConfig(t), RunKind: model.RunRaid}
	for _, id := range []string{"f1", "f2", "f3"} {
		in.Fights[id] = explainFight(id, true)
		fs := model.FightScore{FightID: id, PlayerID: "p", Role: "dps", Tenths: model.Some(1000), Coverage: 100}
		for _, name := range []string{"output", "activity"} {
			p := part(name, 1000, counts("baseline_players", 2))
			if slices.Contains(offTank, id) {
				p = model.Part{Name: name, NotBuilt: true}
			}
			fs.Parts = append(fs.Parts, p)
		}
		if slices.Contains(offTank, id) {
			fs.Flags = append(fs.Flags, "offTank")
		}
		fs.Parts = append(fs.Parts, part("mechanics", 1000, counts("owned_deaths", 0, "measured.deaths", 1, "points_tenths.deaths", 1000)))
		in.Night.Fights = append(in.Night.Fights, fs)
	}
	in.Night.PlayerID, in.Night.Tenths, in.Night.Coverage = "p", model.Some(1000), 100
	in.Summary = score.NightSummary{Role: "dps", Parts: map[string]*big.Rat{"output": rat(1000), "activity": rat(1000), "mechanics": rat(1000)}}
	return in
}

// 17 (1.9.11 R2, one line since scoring 1.12.0): the off-tank pulls of a
// damage dealer's night, and no line without one.
func TestExplain_OffTankWhyLine(t *testing.T) {
	if why, _ := ExplainPlayer(offTankInput(t, "f1", "f3")); !slices.Equal(why, []string{strings.Replace(offTankWhy, "1 boss pull", "2 boss pulls", 1)}) {
		t.Fatalf("why = %q, want one line for the 2 off-tank pulls", why)
	}
	if why, _ := ExplainPlayer(offTankInput(t, "f2")); !slices.Equal(why, []string{offTankWhy}) {
		t.Fatalf("why = %q, want one off-tank line", why)
	}
	if why, _ := ExplainPlayer(offTankInput(t)); len(why) != 0 {
		t.Fatalf("no off-tank pull: why = %q", why)
	}
}
