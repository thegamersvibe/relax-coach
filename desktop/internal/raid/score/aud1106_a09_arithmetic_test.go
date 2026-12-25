package score

import (
	"fmt"
	"math/big"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func a09Rules() cfg.Config {
	var c cfg.Config
	step := 0.1
	c.Scoring.RoundingStep = &step
	n := &c.Scoring.Night
	n.ProgressRule = "tonight"
	n.KillWeight = 1
	n.WipeWeight = .5
	n.FarmWipeWeight = .25
	n.FarmWipeCap = .2
	n.MinCoveragePullMs = 10000
	n.TrashShare = .05
	n.MaxTrashShare = .05
	n.MinBossShare = .95
	q := &c.Scoring.Confidence
	q.MinCoverage = .6
	q.ProvisionalMinCoverage = .15
	q.ShortFightWeight = .5
	return c
}

// Independent rule oracle: one progress wipe, a kill, one sub-10s
// progress wipe, N farm wipes, one trash. All scores are stored tenths.
// Farm is capped at one fourth of the nonfarm boss weight in each pool.
func TestA09NightOracle(t *testing.T) {
	c := a09Rules()
	for farms := 0; farms <= 9; farms++ {
		var n nightTotals
		for i := 0; i < 4+farms; i++ {
			f := model.Fight{Boss: i != 3, DurationMs: model.Some(60000), Success: model.Some(0)}
			fs := model.FightScore{Tenths: model.Some(300)}
			cov := integer(50)
			switch i {
			case 0:
				fs.Tenths = model.Some(900)
				cov = integer(100)
			case 1:
				f.Success = model.Some(1)
				fs.Tenths = model.Some(700)
				cov = integer(75)
			case 2:
				f.DurationMs = model.Some(3000)
				fs.Flags = []string{"lowConfidenceFight"}
				fs.Tenths = model.Some(100)
				cov = integer(100)
			case 3:
				fs.Tenths = model.Some(500)
				cov = integer(100)
			}
			n.include(f, fs, cov, i >= 4, model.RunRaid, c)
		}
		// Weight units: eighths. The nonfarm scored masses are 800,600,400;
		// the short pull is absent in the separate coverage pool.
		sf, cf := min(2*farms, 5), min(2*farms, 4)
		mass := 1800 + 50*sf
		boss := 800*900 + 600*700 + 400*100 + 50*sf*300
		want := (19*boss + 500*mass + 10*mass) / (20 * mass)
		coverage := big.NewRat(int64(19*(1400+50*cf)+100*(16+cf)), int64(20*(16+cf)))
		got, shown, exact := n.result(c, false)
		if got != model.Some(int64(want)) || exact.Cmp(coverage) != 0 || int64(shown) != coverage.Num().Int64()/coverage.Denom().Int64() {
			t.Fatalf("farms %d: %v %d %s vs %d %s", farms, got, shown, exact, want, coverage)
		}
	}
}

func TestA09StageBoundaries(t *testing.T) {
	c := a09Rules()
	// The evidence's rounded submeasures must not enter the part mean.
	p := makePart("output", []measure{{"a", big.NewRat(8505, 100)}, {"b", big.NewRat(8503, 100)}}, map[string]float64{"a": 50, "b": 50}, map[string]int64{}, c)
	if p.Evidence.Counts["points_tenths.a"] != 851 || p.Tenths != model.Some(850) {
		t.Fatal(p)
	}
	q := makePart("activity", []measure{{"a", big.NewRat(8505, 100)}}, map[string]float64{"a": 100}, map[string]int64{}, c)
	f, _, _ := combine([]partResult{p, q}, map[string]float64{"output": 50, "activity": 50}, c)
	if q.Tenths != model.Some(851) || f != model.Some(851) {
		t.Fatal(q, f)
	}
	var n nightTotals
	for _, v := range []model.Opt{p.Tenths, q.Tenths} {
		n.include(model.Fight{Boss: true}, model.FightScore{Tenths: v}, integer(100), false, model.RunRaid, c)
	}
	if v, _, _ := n.result(c, false); v != model.Some(851) {
		t.Fatal(v)
	}
	// The part and fight floor are not the input to a fractional threshold.
	c.Scoring.Confidence.MinCoverage = .605
	p = makePart("output", []measure{{"x", integer(70)}}, map[string]float64{"x": 60.5, "y": 39.5}, map[string]int64{}, c)
	v, shown, exact := combine([]partResult{p}, map[string]float64{"output": 100}, c)
	if shown != 60 || p.Coverage != 60 || exact.Cmp(big.NewRat(121, 2)) != 0 {
		t.Fatal(shown, p.Coverage, exact)
	}
	rows := []model.NightScore{{Tenths: v}, {Tenths: v}}
	rank(rows, []*big.Rat{exact, big.NewRat(60499, 1000)}, c)
	if !rows[0].Rank.Present || rows[1].UnrankedReason != model.ReasonLowCoverage {
		t.Fatal(rows)
	}
}

func TestA09ShuffleRanks(t *testing.T) {
	for shift := 0; shift < 6; shift++ {
		scores := []int64{902, 902, 901, 0, 990, 990}
		wants := []int64{1, 1, 3, 0, 0, 0}
		reasons := []string{"", "", "", model.ReasonNotEnoughData, model.ReasonLowCoverage, model.ReasonLoneTank}
		rows := make([]model.NightScore, 6)
		cov := make([]*big.Rat, 6)
		for i, score := range scores {
			j := (i + shift) % 6
			cov[j] = integer(60)
			if i >= 4 {
				cov[j] = integer(59)
			}
			if i != 3 {
				rows[j].Tenths = model.Some(score)
			}
			if i == 5 {
				rows[j].UnrankedReason = model.ReasonLoneTank
			}
		}
		rank(rows, cov, a09Rules())
		for i, r := range wants {
			x := rows[(i+shift)%6]
			if x.Rank.V != r || x.Rank.Present != (r > 0) || x.UnrankedReason != reasons[i] {
				t.Fatalf("shift=%d i=%d: %+v", shift, i, x)
			}
		}
	}
}

// Supply an accepted (maximum) add-only part to each role. The decision to
// accept it belongs to the measure; this test starts at combine, exercises
// both farm pools, and holds every competitor fixed at the off score.
func TestA09AddOnlyThroughRank(t *testing.T) {
	t.Parallel()
	c := a09Rules()
	for _, role := range []string{"dps", "healer", "tank"} {
		for _, percent := range []int64{0, 14, 15, 59, 60, 61, 100} {
			for mask := 1; mask < 16; mask++ {
				var off model.NightScore
				var offCov *big.Rat
				var fights []model.Fight
				for i := 0; i < 4; i++ {
					f := model.Fight{ID: fmt.Sprint(i), StartMs: int64(i+1) * 70000, Boss: true, DurationMs: model.Some(60000), Success: model.Some(0)}
					if i == 1 {
						f.Success = model.Some(1)
					}
					fights = append(fights, f)
				}
				for _, on := range []bool{false, true} {
					var totals nightTotals
					var row model.NightScore
					for i, f := range fights {
						base := makePart("mechanics", []measure{{"m", integer(int64(40 + 10*i))}}, map[string]float64{"m": float64(percent)}, map[string]int64{}, c)
						u := partResult{Part: model.Part{Name: "utility", NotBuilt: true}}
						if on && mask&(1<<i) != 0 && percent >= 15 {
							u = makePart("utility", []measure{{"x", integer(100)}}, map[string]float64{"x": 100}, map[string]int64{}, c)
							u.addOnly = true
						}
						v, cov, exact := combine([]partResult{base, u}, map[string]float64{"mechanics": 50, "utility": 25}, c)
						fs := model.FightScore{Role: role, FightID: f.ID, Tenths: v, Coverage: cov, Parts: []model.Part{base.Part, u.Part}}
						if on {
							b := off.Fights[i]
							if cov != b.Coverage || v.Present != b.Tenths.Present || v.V < b.Tenths.V {
								t.Fatal(role, percent, mask, i)
							}
						}
						totals.include(f, fs, exact, i > 1, model.RunRaid, c)
						row.Fights = append(row.Fights, fs)
					}
					v, cov, exact := totals.result(c, false)
					row.Tenths, row.Coverage = v, cov
					if !on {
						off = row
						offCov = exact
						continue
					}
					rows := []model.NightScore{row, off}
					rank(rows, []*big.Rat{exact, offCov}, c)
					if cov != off.Coverage || exact.Cmp(offCov) != 0 || v.Present != off.Tenths.Present || v.V < off.Tenths.V || rows[0].Rank.Present != rows[1].Rank.Present || rows[0].Rank.V > rows[1].Rank.V || rows[0].UnrankedReason != rows[1].UnrankedReason {
						t.Fatalf("%s %d %d: %v vs %v", role, percent, mask, v, off.Tenths)
					}
					sum, err := NightRoleParts(model.RunRaid, fights, row, c)
					if err != nil || (sum.Parts["utility"] != nil) != (percent >= 15) {
						t.Fatal(err, sum)
					}
				}
			}
		}
	}
}

func TestA09CoverageWithinFixedCoreSet(t *testing.T) {
	c := a09Rules()
	for k := int64(0); k <= 100; k++ {
		var n nightTotals
		regular := model.Fight{Boss: true, DurationMs: model.Some(60000)}
		fs := model.FightScore{Tenths: model.Some(800)}
		n.include(regular, fs, integer(k), false, model.RunRaid, c)
		fs.Flags = []string{model.FlagOffTank}
		fs.Role = "dps"
		n.include(regular, fs, integer(100-k), false, model.RunRaid, c)
		regular.DurationMs = model.Some(9999)
		fs.Flags = []string{"lowConfidenceFight"}
		n.include(regular, fs, integer(100-k), false, model.RunRaid, c)
		if _, shown, exact := n.result(c, false); shown != int(k) || exact.Cmp(integer(k)) != 0 {
			t.Fatal(k, shown, exact)
		}
	}
}
