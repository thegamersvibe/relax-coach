package fights

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

// Shipped rules: Blackrock Spire (229) is deliberately unlisted (it also hosts
// the 5-man lower spire), so the group-size rule decides.
const blackrockSpire = 229

// An unlisted instance whose encounter line reports 5 (as Blackrock Spire
// does for both its party and raid runs) is classified by the affiliated
// players actually seen in the boss fight, without COMBATANT_INFO lines:
// a raid group of 10 (raid affiliation) is a raid; a 5-man party (one "mine"
// plus four "party" members) is not, even when two different parties clear
// the same instance in one log.
func TestReportedFiveClassifiedByAffiliatedPlayers(t *testing.T) {
	cases := []struct {
		name  string
		flags []uint32
		runs  int
		want  model.RunKind
	}{
		{"raid group of 10", repeatFlags(0x514, 10), 1, model.RunRaid},
		{"five-man party", append([]uint32{0x511}, repeatFlags(0x512, 4)...), 1, model.RunUnknown},
		{"two five-man parties, one each", append([]uint32{0x511}, repeatFlags(0x512, 4)...), 2, model.RunUnknown},
	}
	shipped, err := raidrules.Config()
	if err != nil {
		t.Fatal(err)
	}
	if kind, listed := shipped.InstanceKind(blackrockSpire, 5); listed || kind != model.RunUnknown {
		t.Fatalf("shipped rules list Blackrock Spire (kind=%v listed=%v); this test assumes it is unlisted", kind, listed)
	}
	p := params()
	p.InstanceKind = shipped.InstanceKind
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var es []model.Event
			at := int64(1000)
			for run := 0; run < c.runs; run++ {
				start, end := modeltest.Encounter(model.Encounter{ID: 7, Name: giant.Name, InstanceID: model.Some(blackrockSpire), Difficulty: 1, GroupSize: 5, Success: model.Some(1), FightMs: model.Some(50000)}, at, at+50000)
				es = append(es, start)
				for i, fl := range c.flags {
					a := modeltest.Player(fmt.Sprintf("Invented%d%02d-Meadow-PvP-EU", run, i))
					a.Flags = fl
					es = append(es, modeltest.At(at+int64(1+i)).Src(a).Dst(giant).Damage(5, -1).Build())
				}
				es = append(es, end)
				at += 10 * 60 * 1000 // a separate run: well past the re-entry gap
			}
			r := build(t, es, p)
			if len(r.Runs) == 0 {
				t.Fatal("no run built")
			}
			for i, run := range r.Runs {
				if run.Kind != c.want || run.Listed {
					t.Fatalf("run %d: kind=%v listed=%v, want %v unlisted (observed size %d)", i, run.Kind, run.Listed, c.want, run.Fights[0].ObservedGroupSize)
				}
				if _, ok := run.RaidNight(); ok != (c.want == model.RunRaid) {
					t.Fatalf("run %d: raid night admission %v, want %v", i, ok, c.want == model.RunRaid)
				}
			}
		})
	}
}

func repeatFlags(fl uint32, n int) []uint32 {
	out := make([]uint32, n)
	for i := range out {
		out[i] = fl
	}
	return out
}
