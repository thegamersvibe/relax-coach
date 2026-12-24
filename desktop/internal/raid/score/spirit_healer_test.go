package score_test

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func inTime(es []model.Event) []model.Event {
	slices.SortStableFunc(es, func(a, b model.Event) int { return int(a.TimeMs - b.TimeMs) })
	return es
}

func with(f model.Fight, es ...model.Event) model.Fight {
	f.Events = inTime(append(slices.Clone(f.Events), es...))
	return f
}

// spiritEnds are the ways the log ends a spirit: a late line, an early one, or
// none because the pull ended.
var spiritEnds = []struct {
	name string
	kill int64
	line int64
}{{"15 s", 125000, 140000}, {"3 s", 125000, 128000}, {"pull ends", 150000, 0}}

// The spirit's full mana does not end the priest's dry stretch: he missed the
// potion while he lived.
func TestSpiritManaIsNotHis(t *testing.T) {
	c := manaConfig(t)
	for _, tc := range spiritEnds {
		f, a, b, _ := manaFight()
		spirit := hurt(tc.kill+500, f, a, 10000)
		spirit.PowerType, spirit.Power, spirit.PowerMax = model.Some(0), model.Some(10000), model.Some(10000)
		es := []model.Event{manaAt(101000, a, 50), manaAt(101000, b, 60), manaAt(tc.kill-1000, a, 5), killingHit(tc.kill, f, a), spirit}
		if tc.line > 0 {
			es = append(es, died(tc.line, a))
		}
		n := manaPart(t, score.Score([]model.Fight{with(f, es...)}, nil, nil, c), a)
		k := n.Evidence.Counts
		if n.Tenths != model.Some(0) || k["dry_episodes"] != 1 || k["dry_ready_ms"] != 1000 || k["mana_last_pct"] != 5 {
			t.Errorf("%s: %+v, want one missed chance of 1000 ms", tc.name, n)
		}
	}
}

// A spirit is nobody's patient, whatever health it shows, and what the priest
// heals as one still counts as his activity.
func TestSpiritIsNoPatientAndHealsCount(t *testing.T) {
	c := shareConfig(t, nil)
	for _, tc := range spiritEnds {
		f := shareFight(true, shareRow{"healer", "PRIEST.holy", 20000}, shareRow{"dps", "WARRIOR.fury", 60000}, shareRow{"healer", "PRIEST.holy", 40000})
		me, warrior, other := f.Players[0], f.Players[1], f.Players[2]
		es := []model.Event{killingHit(tc.kill, f, me), hurt(tc.kill+500, f, me, 5000)}
		if tc.line > 0 {
			es = append(es, died(tc.line, me))
		}
		need := part(t, playerScore(t, shareNight(model.RunRaid, with(f, es...), c), other), "activity").Evidence.Counts["need_ms"]
		if need != 0 {
			t.Errorf("%s: the spirit is a patient for %d ms", tc.name, need)
		}
		es = append(es, hurt(100001, f, warrior, 5000))
		active := func(more ...model.Event) int64 {
			g := with(f, append(slices.Clone(es), more...)...)
			return part(t, playerScore(t, shareNight(model.RunRaid, g, c), me), "activity").Evidence.Counts["need_active_ms"]
		}
		if d := active(castBy(tc.kill+1000, me, flashHeal)) - active(); d != 1500 {
			t.Errorf("%s: a heal as a spirit gives %d ms of activity, want 1500", tc.name, d)
		}
	}
}
