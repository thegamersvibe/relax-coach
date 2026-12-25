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

// A priest's death is one harm, at the hit that killed him. The health his
// spirit shows does not make him alive again, so the late death line is no
// second harm to the other healer's dry stretch from 120 s on.
func TestSpiritDeathIsOneHarm(t *testing.T) {
	for at, want := range map[int64]int64{118000: 0, 122000: 1} {
		f, a, _ := wastedFight()
		b := f.Players[1]
		g := with(f, killingHit(at, f, b), hurt(at+500, f, b, 10000), died(at+15000, b))
		if got := wastedMeasured(t, g, a); got != want {
			t.Errorf("killed at %d: wasted mana measured %d, want %d", at, got, want)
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

// Case 4: dry, dead within the least length, and a potion only after the
// revival: the chance before the death stays missed.
func TestLaterPotionKeepsTheMiss(t *testing.T) {
	c := manaConfig(t)
	for _, tc := range []struct {
		name            string
		dead            int64 // his death, after 120 s dry
		potion          int64 // 0 for none
		missed, credits int64
		tenths          int64
	}{
		{"back for 1 s, then a potion", 1000, 126500, 1, 0, 0},
		{"back for 4 s, then a potion", 1000, 129600, 2, 1, 500},
		{"no potion at all", 1000, 0, 1, 0, 0},
		{"a full least length, then a potion", 2500, 129600, 2, 1, 500},
	} {
		f, a, b, _ := manaFight()
		es := []model.Event{manaAt(101000, a, 50), manaAt(101000, b, 60), manaAt(120000, a, 5), killingHit(120000+tc.dead-20, f, a), died(120000+tc.dead, a),
			{Kind: model.Resurrect, TimeMs: 125000, Dst: a}, hurt(126000, f, a, 8000)}
		if tc.potion > 0 {
			es = append(es, castBy(tc.potion, a, majorManaPotion), manaAt(tc.potion+100, a, 56))
		}
		m := manaPart(t, score.Score([]model.Fight{with(f, es...)}, nil, nil, c), a)
		k := m.Evidence.Counts
		t.Logf("%s: %v %v", tc.name, m.Tenths, k)
		if k["dry_opportunities"] != tc.missed || k["dry_credited"] != tc.credits || m.Tenths != model.Some(tc.tenths) {
			t.Errorf("%s: %v of %d chances with %d taken, want %d of %d/%d", tc.name, m.Tenths, k["dry_opportunities"], k["dry_credited"], tc.tenths, tc.missed, tc.credits)
		}
	}
}

// woundedPair is a 60 s pull in which two priests are each other's only
// patient. The first may die at 21 s (back at 30 s) and be killed at 51 s; more
// are further lines.
func woundedPair(t *testing.T, first, second bool, more func(f model.Fight, a model.Actor) []model.Event) model.Part {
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
		f.Events = append(f.Events, hurt(120999, f, a, 0), died(121000, a), model.Event{TimeMs: 130000, Dst: a, Kind: model.Resurrect})
	}
	if second {
		f.Events = append(f.Events, hurt(151000, f, a, 0))
	}
	if more != nil {
		f.Events = append(f.Events, more(f, a)...)
	}
	f.Events = inTime(f.Events)
	return part(t, playerScore(t, shareNight(model.RunRaid, f, manaConfig(t)), a), "activity")
}

// The spirit's full health does not heal the priest's wound in the comparison
// as if he had lived, however the log ends the spirit.
func TestSpiritHealthNeverEasesActivity(t *testing.T) {
	type lines = func(f model.Fight, a model.Actor) []model.Event
	ends := map[string]lines{
		"death line":   func(f model.Fight, a model.Actor) []model.Event { return []model.Event{died(154000, a)} },
		"line at once": func(f model.Fight, a model.Actor) []model.Event { return []model.Event{died(151001, a)} },
		"pull ends":    func(f model.Fight, a model.Actor) []model.Event { return nil },
		"logged twice": func(f model.Fight, a model.Actor) []model.Event {
			return []model.Event{died(151001, a), died(166000, a)}
		},
	}
	for _, first := range []bool{false, true} {
		control := woundedPair(t, first, false, nil)
		if want := map[bool]int64{false: 337, true: 233}[first]; control.Tenths != model.Some(want) {
			t.Fatalf("fixture, first death %v: %v, want %d", first, control.Tenths, want)
		}
		for name, end := range ends {
			got := woundedPair(t, first, true, func(f model.Fight, a model.Actor) []model.Event {
				return append(end(f, a), hurt(151500, f, a, 10000))
			})
			if got.Tenths != control.Tenths {
				t.Errorf("%s, first death %v: %v, alive %v", name, first, got.Tenths, control.Tenths)
			}
		}
	}
	// His own health after the revival is no spirit's: healed there, he is no
	// patient any more in either comparison.
	revived := func(hp int64) model.Part {
		return woundedPair(t, false, true, func(f model.Fight, a model.Actor) []model.Event {
			return []model.Event{hurt(151500, f, a, 10000), {TimeMs: 152000, Dst: a, Kind: model.Resurrect}, hurt(152001, f, a, hp)}
		})
	}
	if hurtStill, healed := revived(5000), revived(10000); hurtStill.Tenths.V >= healed.Tenths.V {
		t.Errorf("revived hurt %v, revived healed %v: his own health must count", hurtStill.Tenths, healed.Tenths)
	}
}
