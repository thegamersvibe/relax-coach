package pipeline

import (
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

type addsPull struct {
	boss, adds, fight, alive, typical, players, num, den int
	role                                                 string
	tenths                                               int64
}

func (a addsPull) part() model.Part {
	return part("output", a.tenths, counts("boss_damage", a.boss, "add_damage", a.adds, "add_weight_num", a.num, "add_weight_den", a.den,
		"fight_ms", a.fight, "alive_ms", a.alive, "baseline_damage_num", a.typical, "baseline_damage_den", 1000, "baseline_players", a.players,
		"measured.boss_damage", 1, "points_tenths.boss_damage", int(a.tenths)))
}

// addsCard is the finished card of a night with an empty first wipe and the
// given pull as its second; one leaves only that pull on the card.
func addsCard(t *testing.T, a addsPull, one bool) []string {
	t.Helper()
	in := d32TwoAttempts(t, false)
	in.Summary.Role = a.role
	in.Summary.Parts["output"] = big.NewRat(a.tenths, 10)
	kill := &in.Night.Fights[1]
	kill.Role, kill.Parts[0] = a.role, a.part()
	wipe := &in.Night.Fights[0]
	wipe.Role = a.role
	wipe.Parts = slices.Clone(wipe.Parts)
	wipe.Parts[0] = part("output", 1000, counts("boss_damage", 1, "fight_ms", 1, "alive_ms", 1))
	if one {
		in.Night.Fights = in.Night.Fights[1:]
	}
	why, _ := raiderCard(nil, in)
	return why
}

func TestAddsLineOnTheCard(t *testing.T) {
	const dps, tank = "dps", "tank"
	start := "Pull 2: You did 412,000 damage to the boss and 96,000 to adds that had to die. Adds count half, so that's 1,533 a second"
	for _, tc := range []struct {
		name string
		pull addsPull
		want string
	}{
		{"more", addsPull{412000, 96000, 300000, 300000, 1420, 12, 1, 2, dps, 780}, start + ". That's 8% more than our typical damage dealer, who did 1,420."},
		{"dead for part", addsPull{412000, 96000, 300000, 200000, 1420, 12, 1, 2, dps, 780}, start + " over the full 5:00. That's 8% more than our typical damage dealer, who did 1,420."},
		{"no damage to adds", addsPull{412000, 0, 300000, 300000, 1420, 12, 1, 2, dps, 654}, "Pull 2: You did 412,000 damage to the boss and none to adds that had to die. That's 1,373 a second. That's 3% less than our typical damage dealer, who did 1,420."},
		{"no damage to the boss", addsPull{0, 11660, 10000, 10000, 1420, 12, 1, 2, dps, 0}, "Pull 2: You did no damage to the boss and 11,660 to adds that had to die. Adds count half, so that's 583 a second. That's half or less of what our typical damage dealer did, which was 1,420."},
		{"0 points", addsPull{100000, 1001, 300000, 300000, 1420, 12, 1, 2, dps, 0}, "Pull 2: You did 100,000 damage to the boss and 1,001 to adds that had to die. Adds count half, so that's 335 a second. That's half or less of what our typical damage dealer did, which was 1,420."},
		{"level", addsPull{412000, 96000, 300000, 300000, 1530, 6, 1, 2, tank, 702}, start + ". That's level with our typical tank, who did 1,530."},
		{"4 others", addsPull{412000, 96000, 300000, 300000, 1420, 5, 1, 2, tank, 780}, start + ". Here you're compared with our other tanks."},
		{"another weight", addsPull{412000, 96000, 300000, 300000, 1420, 12, 2, 5, dps, 757}, "Pull 2: You did 412,000 damage to the boss and 96,000 to adds that had to die. Adds count 40%, so that's 1,501 a second. That's 6% more than our typical damage dealer, who did 1,420."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, one := range []bool{false, true} {
				why := addsCard(t, tc.pull, one)
				i := slices.Index(why, tc.want)
				if i < 1 || !strings.Contains(why[i-1], "Example: pull 2, ") || strings.Count(strings.Join(why, "\n"), "adds that had to die") != 1 {
					t.Errorf("one pull %v: want %q\nstraight after its Output line, once, in\n%s", one, tc.want, strings.Join(why, "\n"))
				}
			}
		})
	}
	// 100 points lose nothing, so a card never names such a pull; the site does.
	full := addsPull{412000, 96000, 300000, 300000, 1100, 12, 1, 2, dps, 1000}
	if got, want := addsLine(2, full.part(), dps), start+". That's at least 30% more than our typical damage dealer, who did 1,100."; got != want {
		t.Errorf("full points: %q", got)
	}
}

// Without the new counts the card is word for word the one of before, and
// eight figures everywhere still fit the 240 units of a line.
func TestAddsLineLimits(t *testing.T) {
	a := addsPull{412000, 96000, 300000, 300000, 1420, 12, 1, 2, "dps", 780}
	with := addsCard(t, a, false)
	a.num, a.den = 0, 0
	without := addsCard(t, a, false)
	if i := slices.IndexFunc(with, func(l string) bool { return strings.Contains(l, "adds that") }); i < 0 || !slices.Equal(slices.Delete(slices.Clone(with), i, i+1), without) {
		t.Errorf("without the counts:\n%s\nwith them:\n%s", strings.Join(without, "\n"), strings.Join(with, "\n"))
	}
	long := addsLine(999, addsPull{88345678, 73456789, 3600000, 3500000, 24680, 14, 1, 3, "dps", 0}.part(), "dps")
	if n := result.LineUnits(long); n < 200 || n > result.ExplainMaxLineUnits {
		t.Errorf("%d units: %q", n, long)
	}
}

// The night's pooled ratio uses the same worth as the group's middle: 460,000
// against 1,420 a second for 300 s.
func TestAddsInThePooledRatio(t *testing.T) {
	in := d32TwoAttempts(t, false)
	in.Night.Fights = in.Night.Fights[1:]
	in.Night.Fights[0].Parts[0] = addsPull{412000, 96000, 300000, 300000, 1420, 12, 1, 2, "dps", 780}.part()
	if e := gather(in, "output"); e.bossOwn.Cmp(big.NewRat(460000, 1)) != 0 || e.bossRef.Cmp(big.NewRat(426000, 1)) != 0 {
		t.Errorf("own %v, middle %v", e.bossOwn, e.bossRef)
	}
	if got := outputWorth(counts("boss_damage", 6000)); got.Cmp(big.NewRat(6000, 1)) != 0 {
		t.Errorf("without a list %v", got)
	}
}

// The stored night keeps a card's first eight lines (result/explain_caps.go).
// The adds line stands second, with every other line behind it in its order.
func TestAddsLineOnAFullCard(t *testing.T) {
	in := d32TwoAttempts(t, false)
	in.Night.Fights[1].Parts[0] = addsPull{412000, 96000, 300000, 300000, 1420, 12, 1, 2, "dps", 0}.part()
	in.Night.Fights[0].Parts[0] = part("output", 1000, counts("boss_damage", 1, "fight_ms", 1, "alive_ms", 1))
	in.Summary.Parts["output"] = big.NewRat(0, 1)
	in.Summary.Parts["preparation"] = big.NewRat(50, 1)
	why, _ := raiderCard(nil, in)
	t.Log(len(why), strings.Join(why, "\n"))
	if len(why) < 6 || !strings.HasPrefix(why[0], "Output ") || !strings.HasPrefix(why[1], "Pull 2: You did 412,000") {
		t.Errorf("%d lines:\n%s", len(why), strings.Join(why, "\n"))
	}
}
