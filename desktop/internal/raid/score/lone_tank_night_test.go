package score_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func tankMechanicsConfig(t *testing.T) cfg.Config {
	c := config(t)
	c.Scoring.Weights.Tank = cfg.PartWeights{Mechanics: 100}
	c.Scoring.Weights.DPS = cfg.PartWeights{Output: 100}
	c.Scoring.MeasureWeights["mechanics"] = map[string]float64{"deaths": 100}
	return c
}

func nightFights(t *testing.T, bosses, pulls [][]string) []model.Fight {
	t.Helper()
	var out []model.Fight
	for i, roles := range append(append([][]string{}, bosses...), pulls...) {
		f := fixture(roles...)
		f.ID, f.Boss = fmt.Sprintf("night-fight-%d", i), i < len(bosses)
		out = append(out, f)
	}
	return out
}

// checkStream requires the streaming path to agree with batch scoring. The
// fixtures' segmentation label equals their admission label, passed as kind.
func checkStream(t *testing.T, kind model.RunKind, fights []model.Fight, c cfg.Config) {
	t.Helper()
	stream := score.NewNight(kind, fights, nil, c)
	for _, f := range fights {
		stream.Fight(f, nil)
		stream.Result()
	}
	if !reflect.DeepEqual(stream.Result(), score.Score(fights, nil, nil, c)) {
		t.Fatal("streaming lone-tank judgement diverged from batch")
	}
}

// Ruling S1 (a): two tanks share both bosses; one trash pull has only tank 0.
// Solo-tanking a pull on a two-tank night never unranks him.
func TestLoneTankJudgedPerNightSoloPull(t *testing.T) {
	c := tankMechanicsConfig(t)
	two := []string{"tank", "tank", "dps"}
	solo := []string{"tank", "dps", "dps"}
	for _, order := range []string{"pull-last", "pull-first"} {
		fights := nightFights(t, [][]string{two, two}, [][]string{solo})
		if order == "pull-first" {
			fights = append([]model.Fight{fights[2]}, fights[:2]...)
		}
		got := score.Score(fights, nil, nil, c)
		for i := 0; i < 2; i++ {
			n := playerScore(t, got, fights[1].Players[i])
			if !n.Rank.Present || n.UnrankedReason != "" {
				t.Fatalf("%s tank %d: rank=%v reason=%q", order, i, n.Rank, n.UnrankedReason)
			}
		}
		checkStream(t, model.RunRaid, fights, c)
	}
}

// Ruling S1 (b) and its edges: a tank is lone only when NO other night-role
// tank tanked (acted, alive) in one of the night's boss fights.
func TestLoneTankJudgedPerNightTrueLoneTank(t *testing.T) {
	c := tankMechanicsConfig(t)
	lone := "no second tank to compare with"
	for _, tc := range []struct {
		name          string
		bosses, pulls [][]string
		edit          func(fights []model.Fight)
		want          string
	}{
		{
			// The other player tanks only a trash pull and is dps on bosses.
			name: "alone-on-every-boss", want: lone,
			bosses: [][]string{{"tank", "dps", "dps"}, {"tank", "dps", "dps"}},
			pulls:  [][]string{{"dps", "tank", "dps"}},
		},
		{
			// Tanked one boss with a dps night role: since 1.9.11 (R3) anyone
			// who held a boss is a second tank, whatever his night role.
			name: "boss-tank-with-dps-night-role", want: "",
			bosses: [][]string{{"tank", "tank", "dps"}, {"tank", "dps", "dps"}, {"tank", "dps", "dps"}},
		},
		{
			// A night-role tank who never tanked a boss fight is not a peer.
			name: "night-role-tank-on-trash-only", want: lone,
			bosses: [][]string{{"tank"}, {"tank"}},
			pulls:  [][]string{{"dps", "tank"}, {"dps", "tank"}},
		},
		{
			// Dead from the pull: acted, but alive for 0 ms in every boss fight.
			name: "second-tank-never-alive", want: lone,
			bosses: [][]string{{"tank", "tank", "dps"}, {"tank", "tank", "dps"}},
			edit: func(fights []model.Fight) {
				for i := range fights {
					p := fights[i].Players[1]
					// His own lines are ticks (1.10.4: a cast would prove life).
					fights[i].Events = append(corpseTicks(fights[i].Events, p), model.Event{TimeMs: fights[i].StartMs, Kind: model.UnitDied, DiedFlag: model.Some(0), Dst: p})
				}
			},
		},
		{
			// A night member (on both boss rosters as tank, never acting there)
			// who really tanks only trash pulls: trash never makes him a peer.
			// Since #93 a trash-only player is not a raid night member, so
			// this is the case that keeps trash out of the second-tank count.
			name: "member-tank-tanks-trash-only", want: lone,
			bosses: [][]string{{"tank", "tank", "dps"}, {"tank", "tank", "dps"}},
			pulls:  [][]string{{"dps", "tank", "dps"}, {"dps", "tank", "dps"}},
			edit: func(fights []model.Fight) {
				for i := 0; i < 2; i++ {
					p := fights[i].Players[1]
					var kept []model.Event
					for _, e := range fights[i].Events {
						if e.Src.ID != p.ID {
							kept = append(kept, e)
						}
					}
					fights[i].Events = kept
				}
			},
		},
		{
			// Present with the tank role but no own action in any boss fight.
			name: "second-tank-never-observed", want: lone,
			bosses: [][]string{{"tank", "tank", "dps"}, {"tank", "tank", "dps"}},
			edit: func(fights []model.Fight) {
				for i := range fights {
					p := fights[i].Players[1]
					var kept []model.Event
					for _, e := range fights[i].Events {
						if e.Src.ID != p.ID {
							kept = append(kept, e)
						}
					}
					fights[i].Events = kept
				}
			},
		},
		{
			name: "control-paired", want: "",
			bosses: [][]string{{"tank", "tank", "dps"}, {"tank", "tank", "dps"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fights := nightFights(t, tc.bosses, tc.pulls)
			if tc.edit != nil {
				tc.edit(fights)
			}
			got := score.Score(fights, nil, nil, c)
			n := playerScore(t, got, fights[0].Players[0])
			if n.Coverage != 100 || n.Rank.Present != (tc.want == "") || n.UnrankedReason != tc.want {
				t.Fatalf("tank 0: coverage=%d rank=%v reason=%q", n.Coverage, n.Rank, n.UnrankedReason)
			}
			if tc.name == "second-tank-never-alive" {
				// Dead from the pull, he is not a peer for tank 0, but tank 0 is
				// his: a scored night-role tank is never his own peer.
				other := playerScore(t, got, fights[0].Players[1])
				if !other.Tenths.Present || other.UnrankedReason == lone {
					t.Fatalf("dead second tank: score=%v reason=%q", other.Tenths, other.UnrankedReason)
				}
			}
			if tc.name == "night-role-tank-on-trash-only" {
				// In no boss fight, he is not a raid night member (#93's
				// boss-proven membership), so he has no night row at all and
				// cannot be tank 0's peer.
				for _, n := range got {
					if n.PlayerID == fights[2].Players[1].ID {
						t.Fatalf("trash-only tank became a raid night member: %+v", n)
					}
				}
			}
			checkStream(t, model.RunRaid, fights, c)
		})
	}
}

// Healer output is always built (its measures are healer shares, not
// measure_weights), so an unscored healer row must agree with a scored one
// even when the configuration drops output from the healer core list.
func TestUnscoredHealerOutputMatchesScoredRow(t *testing.T) {
	c := config(t)
	c.Scoring.CoreParts["healer"] = []string{"mechanics"}
	c.Scoring.CoreParts["dps"] = []string{"mechanics"}
	delete(c.Scoring.MeasureWeights, "output")
	scored := fixture("healer", "dps", "healer", "dps")
	unscored := scored
	unscored.ID, unscored.Partial = "partial", true
	for i, want := range map[int]bool{0: false, 1: true} {
		for _, f := range []model.Fight{scored, unscored} {
			n := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), f.Players[i])
			if got := part(t, n, "output").NotBuilt; got != want {
				t.Fatalf("player %d fight %s: output not built=%v, want %v", i, f.ID, got, want)
			}
		}
	}
}

// The scorer's own output boundary accepts only the closed reason list.
func TestScoreValidateClosedReasons(t *testing.T) {
	for _, r := range model.UnrankedReasons() {
		if err := score.Validate([]model.NightScore{{PlayerID: "a", UnrankedReason: r}}); err != nil {
			t.Fatalf("%q: %v", r, err)
		}
	}
	if err := score.Validate([]model.NightScore{{PlayerID: "a", UnrankedReason: "lone"}}); err == nil {
		t.Fatal("unknown reason accepted")
	}
}

// A lone tank whose core part is unmeasured all night gets the core reason:
// missing core evidence is reported before the peer guard.
func TestLoneTankCoreReasonFirst(t *testing.T) {
	c := config(t)
	// Preparation is the only part a lone tank can have measured here.
	c.Scoring.Weights.Tank = cfg.PartWeights{Preparation: 100}
	delete(c.Scoring.MeasureWeights, "mechanics")
	f := fixture("tank")
	n := score.Score([]model.Fight{f}, nil, []model.PrepReport{stock(f.Players[0])}, c)[0]
	if !n.Fights[0].Tenths.Present {
		t.Fatal("fixture: the fight needs a scored row")
	}
	if n.Rank.Present || n.UnrankedReason != "core part not measured: mechanics" {
		t.Fatalf("rank=%v reason=%q", n.Rank, n.UnrankedReason)
	}
}

// A player seen only in an unscored (partial) fight keeps the generic
// reason; the night core guard needs at least one scored fight.
func TestUnscoredNightKeepsGenericReason(t *testing.T) {
	c := config(t)
	complete, partial := fixture("dps", "dps"), fixture("dps", "dps", "dps")
	partial.ID, partial.Partial = "partial", true
	got := score.Score([]model.Fight{complete, partial}, nil, nil, c)
	n := playerScore(t, got, partial.Players[2])
	if n.Tenths.Present || n.Rank.Present || n.UnrankedReason != "not enough measured data" {
		t.Fatalf("score=%v rank=%v reason=%q", n.Tenths, n.Rank, n.UnrankedReason)
	}
	if scored := playerScore(t, got, complete.Players[0]); !scored.Tenths.Present || scored.UnrankedReason == "not enough measured data" {
		t.Fatal("control: a player with a scored fight is scored")
	}
}
