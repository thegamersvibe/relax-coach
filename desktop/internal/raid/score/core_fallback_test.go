package score_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// scoreNight scores a run in streaming order and checks the batch form agrees.
func scoreNight(t *testing.T, kind model.RunKind, fights []model.Fight, deaths []model.Death) []model.NightScore {
	t.Helper()
	c := config(t)
	night := score.NewNight(kind, fights, nil, c)
	for _, f := range fights {
		night.Fight(f, deaths)
		night.Result()
	}
	got := night.Result()
	if kind == model.RunRaid && !reflect.DeepEqual(got, score.Score(fights, deaths, nil, c)) {
		t.Fatal("streaming night diverged from batch")
	}
	return got
}

// rowsOf returns the night's rows of the given fights.
func rowsOf(n model.NightScore, ids ...string) []model.FightScore {
	var out []model.FightScore
	for _, fs := range n.Fights {
		for _, id := range ids {
			if fs.FightID == id {
				out = append(out, fs)
			}
		}
	}
	return out
}

// Never drop a score, never let a core-less fight carry it, and keep the
// coverage honest: a night whose core part was measured only in a trash pull
// beside a boss fight lacking that part (a lone DPS's output had no peer
// there) is scored from the pull alone, but its coverage still counts the
// core-less boss at its weight with zero coverage (the pull's 5% trash share),
// so it cannot rank: a raid shows `coverage below ranking minimum`. Before
// 3bd46fe the night had that coverage and no score; 3bd46fe scored every fight
// (73.2, letting the core-less boss dominate); a90304c ranked the pull at its
// own coverage.
func TestThinCoreNightKeepsMeasuredPartsScore(t *testing.T) {
	c := config(t)
	measured := fixture("dps", "dps")
	trash := measured
	trash.ID, trash.Boss = "trash-pull", false
	boss := coreless(measured, "boss-coreless")
	// A death in the core-less boss makes its mechanics differ from the pull's,
	// so the table check below sees whether that fight is read.
	deaths := []model.Death{mt.DeathOf(boss.Players[0], boss.ID, 130000, model.CauseAvoidable).Owner(model.OwnerPlayer, boss.Players[0].Name).Build()}
	p := measured.Players[0]
	for _, kind := range []model.RunKind{model.RunRaid, model.RunDungeon} {
		// Oracle coverage: the same pull with no boss fight keeps the boss
		// share at zero coverage, exactly what a core-less boss now gives (a
		// pull-only night has no admitted boss, so read it as a dungeon).
		alone := playerScore(t, scoreNight(t, model.RunDungeon, []model.Fight{trash}, nil), p)
		for _, fights := range [][]model.Fight{{boss, trash}, {trash, boss}} {
			n := playerScore(t, scoreNight(t, kind, fights, deaths), p)
			pull, core := rowsOf(n, trash.ID), rowsOf(n, boss.ID)
			if len(pull) != 1 || len(core) != 1 || pull[0].UnrankedReason != "" || core[0].UnrankedReason != model.CorePartReason("output") || !core[0].Tenths.Present || core[0].Tenths == pull[0].Tenths {
				t.Fatalf("fixture: pull %+v, core-less boss %+v", pull, core)
			}
			if pull[0].Coverage < 60 || alone.Tenths.Present || alone.Coverage != pull[0].Coverage*5/100 {
				t.Fatalf("oracle: pull coverage %d, pull-only night %v@%d", pull[0].Coverage, alone.Tenths, alone.Coverage)
			}
			// The score is the pull's; the coverage is the 5% trash share of
			// it, far below the ranking minimum (the fixture admits as a raid,
			// so both run labels are judged for a rank).
			if n.Tenths != pull[0].Tenths || n.Coverage != alone.Coverage || n.Rank.Present || n.UnrankedReason != model.ReasonLowCoverage {
				t.Fatalf("kind %v: score=%v coverage=%d rank=%v reason=%q, want the pull's score=%v at coverage=%d, unranked", kind, n.Tenths, n.Coverage, n.Rank, n.UnrankedReason, pull[0].Tenths, alone.Coverage)
			}
			// The officer table reads the same fights as the score.
			got, err := score.NightRoleParts(model.RunRaid, fights, n, c)
			if err != nil {
				t.Fatal(err)
			}
			want, err := score.NightRoleParts(model.RunRaid, fights, model.NightScore{Fights: pull}, c)
			if err != nil {
				t.Fatal(err)
			}
			if len(want.Parts) == 0 || !reflect.DeepEqual(got.Parts, want.Parts) {
				t.Fatalf("table parts %v, want the pull's %v", got.Parts, want.Parts)
			}
		}
	}
}

// A core-less boss fight has zero influence on the score of a night whose core
// part other fights measured: whatever its outcome, deaths or activity, the
// score equals the core-measured pulls' mean exactly. Its coverage counts the
// boss at its weight with zero coverage: the pulls' 5% trash share, the same
// as the pulls with no boss fight at all, which keep the boss share as missing
// evidence for the score too (no score).
func TestCorelessBossHasNoInfluence(t *testing.T) {
	measured := fixture("dps", "dps")
	p := measured.Players[0]
	var pulls []model.Fight
	var pullIDs []string
	for i := 0; i < 2; i++ {
		f := measured
		f.ID, f.Boss = fmt.Sprintf("pull-%d", i), false
		pulls = append(pulls, f)
		pullIDs = append(pullIDs, f.ID)
	}
	// A death in the second pull gives the pulls different scores.
	pullDeath := mt.DeathOf(p, pulls[1].ID, 130000, model.CauseAvoidable).Owner(model.OwnerPlayer, p.Name).Build()
	base := coreless(measured, "boss-coreless")
	variants := map[string]func(f *model.Fight) []model.Death{
		"kill": func(*model.Fight) []model.Death { return nil },
		"wipe": func(f *model.Fight) []model.Death { f.Success = model.Some(0); return nil },
		"death": func(f *model.Fight) []model.Death {
			return []model.Death{mt.DeathOf(p, f.ID, 120000, model.CauseAvoidable).Owner(model.OwnerPlayer, p.Name).Build()}
		},
		"busier": func(f *model.Fight) []model.Death {
			for ms := int64(101000); ms < 160000; ms += 1500 {
				f.Events = append(f.Events, model.Event{TimeMs: ms, Kind: model.CastSuccess, Src: p})
			}
			return nil
		},
	}
	var first *model.NightScore
	coreScores := map[model.Opt]bool{}
	for name, edit := range variants {
		boss := base
		boss.Events = append([]model.Event{}, base.Events...)
		deaths := append([]model.Death{pullDeath}, edit(&boss)...)
		for _, kind := range []model.RunKind{model.RunRaid, model.RunDungeon} {
			for _, fights := range [][]model.Fight{{boss, pulls[0], pulls[1]}, {pulls[0], pulls[1], boss}} {
				n := playerScore(t, scoreNight(t, kind, fights, deaths), p)
				rows, core := rowsOf(n, pullIDs...), rowsOf(n, boss.ID)
				if len(rows) != 2 || rows[0].Tenths == rows[1].Tenths || rows[0].Coverage != rows[1].Coverage || len(core) != 1 || core[0].UnrankedReason != model.CorePartReason("output") || !core[0].Tenths.Present {
					t.Fatalf("%s fixture: pulls %+v, boss %+v", name, rows, core)
				}
				coreScores[core[0].Tenths] = true
				// Equal pull weights and coverage: the night is the mean of
				// the pulls' tenths, rounded half away from zero.
				sum := rows[0].Tenths.V + rows[1].Tenths.V
				if n.Tenths != model.Some((sum+1)/2) || n.Coverage != rows[0].Coverage*5/100 || n.UnrankedReason != model.ReasonLowCoverage || n.Rank.Present {
					t.Fatalf("%s kind %v: score=%v coverage=%d rank=%v reason=%q, want %d coverage=%d unranked", name, kind, n.Tenths, n.Coverage, n.Rank, n.UnrankedReason, (sum+1)/2, rows[0].Coverage*5/100)
				}
				if first == nil {
					first = &n
				} else if n.Tenths != first.Tenths || n.Coverage != first.Coverage {
					t.Fatalf("%s kind %v: night %v@%d differs from %v@%d", name, kind, n.Tenths, n.Coverage, first.Tenths, first.Coverage)
				}
			}
		}
	}
	if len(coreScores) < 2 {
		t.Fatalf("fixture: the core-less boss variants all score %v", coreScores)
	}
	// No boss fight at all: a dungeon player seen only in pulls keeps the boss
	// share as missing evidence, so the same coverage gives no score.
	n := playerScore(t, scoreNight(t, model.RunDungeon, pulls, []model.Death{pullDeath}), p)
	if n.Tenths.Present || n.Coverage != first.Coverage {
		t.Fatalf("pulls without a boss: score=%v coverage=%d, want no score at %d", n.Tenths, n.Coverage, first.Coverage)
	}
}

// When no fight of the role measured the core part, the night keeps the score
// of every fight's measured parts (the same night with no core list), boss
// share included, and is unranked with the core reason.
func TestAllCoreMissingNightFallsBack(t *testing.T) {
	c := config(t)
	free := config(t)
	free.Scoring.CoreParts["dps"] = nil
	c.Scoring.Confidence.MinCoverage, free.Scoring.Confidence.MinCoverage = .1, .1
	measured := fixture("dps", "dps")
	boss := coreless(measured, "boss-coreless")
	pull := coreless(measured, "pull-coreless")
	pull.Boss = false
	p := measured.Players[0]
	deaths := []model.Death{mt.DeathOf(p, boss.ID, 130000, model.CauseAvoidable).Owner(model.OwnerPlayer, p.Name).Build()}
	for _, fights := range [][]model.Fight{{boss, pull}, {pull, boss}} {
		n := playerScore(t, score.Score(fights, deaths, nil, c), p)
		w := playerScore(t, score.Score(fights, deaths, nil, free), p)
		if !w.Tenths.Present || !w.Rank.Present {
			t.Fatalf("oracle: score=%v rank=%v", w.Tenths, w.Rank)
		}
		if n.Tenths != w.Tenths || n.Coverage != w.Coverage || n.Rank.Present || n.UnrankedReason != model.CorePartReason("output") {
			t.Fatalf("all core missing: score=%v/%v coverage=%d/%d rank=%v reason=%q", n.Tenths, w.Tenths, n.Coverage, w.Coverage, n.Rank, n.UnrankedReason)
		}
	}
}

// The reason of a night scored from every fight names the core part no fight
// measured, not the first core-less fight's missing part: utility is never
// measured, output only in the second boss.
func TestFallbackReasonNamesPartUnmeasuredAllNight(t *testing.T) {
	c := config(t)
	c.Scoring.CoreParts["dps"] = []string{"output", "utility"}
	measured := fixture("dps", "dps")
	missing := coreless(measured, "boss-without-output")
	n := playerScore(t, score.Score([]model.Fight{missing, measured}, nil, nil, c), measured.Players[0])
	if n.Fights[0].UnrankedReason != model.CorePartReason("output") || n.Fights[1].UnrankedReason != model.CorePartReason("utility") {
		t.Fatalf("fixture: fight reasons %q, %q", n.Fights[0].UnrankedReason, n.Fights[1].UnrankedReason)
	}
	if !n.Tenths.Present || n.Rank.Present || n.UnrankedReason != model.CorePartReason("utility") {
		t.Fatalf("night score=%v rank=%v reason=%q, want a score unranked with the part no fight measured", n.Tenths, n.Rank, n.UnrankedReason)
	}
}
