package score_test

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// withoutPlayer removes p from a fixture fight: roster, role and events.
func withoutPlayer(f model.Fight, p model.Actor) model.Fight {
	var players []model.Actor
	for _, a := range f.Players {
		if a.ID != p.ID {
			players = append(players, a)
		}
	}
	roles := map[string]string{}
	for id, r := range f.Roles {
		if id != p.ID {
			roles[id] = r
		}
	}
	var events []model.Event
	for _, e := range f.Events {
		if e.Src.ID != p.ID && e.Dst.ID != p.ID {
			events = append(events, e)
		}
	}
	f.Players, f.Roles, f.Events = players, roles, events
	return f
}

// Stock rules: the lone-tank guard never unranks a tank who had a second tank
// on the night's bosses, but the 0.60 coverage floor still applies, and a
// single-tanked boss lowers his coverage (his peer parts are unmeasured there).
// Two tanks and three DPS; the second tank is absent from the last boss.
func TestStockSingleTankedBossLowersCoverage(t *testing.T) {
	t.Parallel()
	c := config(t)
	for _, tc := range []struct {
		name         string
		bosses       int
		soloLast     bool
		prep         bool
		cov, other   int
		ranked       bool
		wantedReason string
	}{
		// 1.9.11: a tank's mechanics coverage leaves out boss_swings (C1)
		// and a pull with no other tank drops output and activity from his
		// denominator (C2), so a paired boss is 51.875/72.5 = .7155 and the
		// single-tanked one 21.875/42.5 = .5147 without prep (.7845/.6324
		// with stock prep). The single-tanked boss still lowers coverage.
		{"3 bosses, no prep", 3, true, false, 64, 71, true, ""},
		{"5 bosses, no prep", 5, true, false, 67, 71, true, ""},
		{"5 bosses, prep", 5, true, true, 75, 78, true, ""},
		{"7 bosses, no prep", 7, true, false, 68, 71, true, ""},
		{"8 bosses, no prep", 8, true, false, 69, 71, true, ""},
		{"12 bosses, no prep", 12, true, false, 69, 71, true, ""},
		{"control: every boss two-tank, no prep", 5, false, false, 71, 71, true, ""},
	} {
		var fs []model.Fight
		for i := 0; i < tc.bosses; i++ {
			f := fixture("tank", "tank", "dps", "dps", "dps")
			f.ID = fmt.Sprintf("boss-%d", i)
			if tc.soloLast && i == tc.bosses-1 {
				f = withoutPlayer(f, f.Players[1])
			}
			fs = append(fs, f)
		}
		var reports []model.PrepReport
		if tc.prep {
			for _, a := range fs[0].Players {
				reports = append(reports, stock(a))
			}
		}
		ns := score.Score(fs, nil, reports, c)
		first, other := playerScore(t, ns, fs[0].Players[0]), playerScore(t, ns, fs[0].Players[1])
		if !first.Tenths.Present || first.Coverage != tc.cov || first.Rank.Present != tc.ranked || first.UnrankedReason != tc.wantedReason {
			t.Fatalf("%s: first tank score=%v coverage=%d rank=%v reason=%q", tc.name, first.Tenths, first.Coverage, first.Rank, first.UnrankedReason)
		}
		// The second tank tanked only paired bosses: full paired coverage, ranked.
		if other.Coverage != tc.other || !other.Rank.Present || other.UnrankedReason != "" {
			t.Fatalf("%s: second tank coverage=%d rank=%v reason=%q", tc.name, other.Coverage, other.Rank, other.UnrankedReason)
		}
	}
}

// A core-less fight adds no points: here it scores 100.0 on its measured part
// while the measured fights score 47.5, so a points leak would move the night
// score. 50% output (core), 50% mechanics, deaths the only mechanics measure.
func TestCorelessFightAddsNoPoints(t *testing.T) {
	c := config(t)
	c.Scoring.Weights.DPS = cfg.PartWeights{Output: 50, Mechanics: 50}
	c.Scoring.MeasureWeights["mechanics"] = map[string]float64{"deaths": 100}
	var measured []model.Fight
	var deaths []model.Death
	for i := 0; i < 4; i++ {
		f := fixture("dps", "dps")
		f.ID = fmt.Sprintf("boss-%d", i)
		measured = append(measured, f)
		deaths = append(deaths, mt.DeathOf(f.Players[0], f.ID, 130000, model.CauseAvoidable).Owner(model.OwnerPlayer, f.Players[0].Name).Build())
	}
	p := measured[0].Players[0]
	control := playerScore(t, score.Score(measured, deaths, nil, c), p)
	if control.Tenths != model.Some(475) || control.Coverage != 100 || !control.Rank.Present {
		t.Fatalf("control: score=%v coverage=%d rank=%v", control.Tenths, control.Coverage, control.Rank)
	}
	missing := coreless(measured[0], "boss-coreless")
	for _, fights := range [][]model.Fight{append(append([]model.Fight{}, measured...), missing), append([]model.Fight{missing}, measured...)} {
		n := playerScore(t, score.Score(fights, deaths, nil, c), p)
		var row model.FightScore
		for _, fs := range n.Fights {
			if fs.FightID == missing.ID {
				row = fs
			}
		}
		if row.Tenths != model.Some(1000) || row.Coverage != 50 || row.UnrankedReason != model.CorePartReason("output") {
			t.Fatalf("core-less row: score=%v coverage=%d reason=%q", row.Tenths, row.Coverage, row.UnrankedReason)
		}
		// Its points would give 4*47.5*1 + 100*0.5 over 4.5 = 53.3.
		if n.Tenths != control.Tenths || n.Coverage != 80 || !n.Rank.Present || n.UnrankedReason != "" {
			t.Fatalf("night with a core-less fight: score=%v (want %v) coverage=%d rank=%v reason=%q", n.Tenths, control.Tenths, n.Coverage, n.Rank, n.UnrankedReason)
		}
	}
}
