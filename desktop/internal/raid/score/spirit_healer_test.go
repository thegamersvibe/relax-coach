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

// deathPair is the reviewer's pull: two priests heal, and the first may die at
// 120 s (back at 130 s) and at 150 s.
func deathPair(t *testing.T, first, second bool) model.Part {
	t.Helper()
	f, a, b, _ := manaFight()
	f.Events = []model.Event{hurt(100000, f, a, 5000), hurt(100000, f, b, 5000), hurt(130001, f, a, 5000)}
	for at := int64(101000); at < 116000; at += 1500 {
		f.Events = append(f.Events, castBy(at, a, flashHeal))
	}
	for at := int64(133000); at < 158500; at += 1500 {
		f.Events = append(f.Events, castBy(at, b, flashHeal))
	}
	if first {
		f.Events = append(f.Events, hurt(119999, f, a, 0), died(120000, a), model.Event{TimeMs: 130000, Dst: a, Kind: model.Resurrect})
	}
	if second {
		f.Events = append(f.Events, hurt(149999, f, a, 0), died(150000, a))
	}
	f.Events = inTime(f.Events)
	return part(t, playerScore(t, shareNight(model.RunRaid, f, manaConfig(t)), a), "activity")
}

// Case 3: a second death does not raise his Activity again.
func TestSecondDeathNeverEasesActivity(t *testing.T) {
	alive, one, two, late := deathPair(t, false, false), deathPair(t, true, false), deathPair(t, true, true), deathPair(t, false, true)
	if alive.Tenths != model.Some(337) || one.Tenths != model.Some(221) {
		t.Fatalf("fixture: alive %v, one death %v, want 33.7 and 22.1", alive.Tenths, one.Tenths)
	}
	if two.Tenths != one.Tenths || late.Tenths.V > alive.Tenths.V {
		t.Errorf("two deaths %v, one %v; only the second %v, alive %v", two.Tenths, one.Tenths, late.Tenths, alive.Tenths)
	}
}
