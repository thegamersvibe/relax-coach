package score_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// A standard (all-target) damage cell is not a boss-damage observation.
// Removing its player must not change anyone else's Output baseline.
func TestA04SeparateDamagePeers(t *testing.T) {
	for _, role := range []string{"tank", "dps"} {
		for _, index := range []int{0, 2} {
			c := foreverConfig(t)
			f := fixture(role, role, role)
			f.EncounterID = 3062
			p, q := f.Players[index], f.Players[1]
			f.Specs = map[string]string{p.ID: "WARRIOR.fury"}
			for i, e := range f.Events {
				if e.Kind == model.Damage && e.Src.ID == p.ID {
					f.Events[i].Amount = model.Some(1000)
				}
				if e.Kind == model.Damage && e.Src.ID == q.ID {
					f.Events[i].Amount = model.Some(10000)
				}
			}
			f.Events = append(f.Events, mt.At(111000).Src(p).Dst(mt.Creature("Drill Target", 47)).Damage(9000, -1).Build())
			got := score.Score([]model.Fight{f}, nil, nil, c)
			if out := part(t, playerScore(t, got, p), "output"); out.Evidence.Counts["compared_total"] != 10000 {
				t.Fatal("control is not external", out)
			}
			want := score.Score([]model.Fight{withoutPlayer(f, p)}, nil, nil, c)
			for _, other := range f.Players {
				if other.ID == p.ID {
					continue
				}
				a := playerScore(t, got, other)
				out := part(t, a, "output")
				if !reflect.DeepEqual(out, part(t, playerScore(t, want, other), "output")) || out.Evidence.Counts["baseline_players"] != 2 || !out.Provisional || !a.Fights[0].Tenths.Present || !a.Tenths.Present || !a.Rank.Present {
					t.Errorf("%s index %d: mixed Output: %v, ranked %v (%s)", role, index, out.Evidence.Counts, a.Rank, a.UnrankedReason)
				}
				if part(t, a, "activity").Evidence.Counts["baseline_players"] != 3 {
					t.Error("damage eligibility leaked to Activity")
				}
			}
		}
	}
}

func TestA04LastDamagePeer(t *testing.T) {
	f := fixture("dps", "dps")
	f.EncounterID = 3062
	p, q := f.Players[0], f.Players[1]
	f.Specs = map[string]string{p.ID: "WARRIOR.fury"}
	c := foreverConfig(t)
	for _, kill := range []int64{1, 0} {
		f.Success = model.Some(kill)
		n := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), q)
		o := part(t, n, "output")
		if kill == 1 {
			if o.Tenths.Present || o.Evidence.Counts[score.NoRolePeer] != 1 || n.Rank.Present || n.UnrankedReason != model.CorePartReason("output") {
				t.Fatalf("last role DPS: %v %v %q", o, n.Rank, n.UnrankedReason)
			}
		} else if !o.Tenths.Present || !o.Provisional || !n.Rank.Present {
			t.Fatal("wipe must retain both role peers", o, n.UnrankedReason)
		}
	}
}
