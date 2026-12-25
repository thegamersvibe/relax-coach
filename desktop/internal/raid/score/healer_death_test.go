package score_test

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// healerPull is a one-minute kill: the priest casts for 30 s from the pull
// on, spread over the pull when slow. The fury warrior is hurt all the time
// (other) or the priest himself is (own).
func healerPull(slow, other, own bool) model.Fight {
	f := shareFight(true, shareRow{"healer", "PRIEST.holy", 0}, shareRow{"dps", "WARRIOR.fury", 60000}, shareRow{"healer", "PRIEST.holy", 40000})
	f.Events = f.Events[1:] // the priest's cast from a zero active time
	step := int64(1500)
	if slow {
		step = 3000
	}
	for at := int64(0); at < 30000/1500*step; at += step {
		f.Events = append(f.Events, castBy(100000+at, f.Players[0], 0))
	}
	if other {
		f.Events = append(f.Events, hurt(100001, f, f.Players[1], 5000))
	}
	if own {
		f.Events = append(f.Events, hurt(100002, f, f.Players[0], 5000))
	}
	return f
}

func died(at int64, p model.Actor) model.Event {
	return model.Event{Kind: model.UnitDied, Dst: p, DiedFlag: model.Some(0), TimeMs: at}
}

// The same casts never score more because the healer died, with or without a
// revival, with and without public numbers: time dead counts for a healer as
// it does for everyone, and need time does not depend on his own life.
func TestHealerDeathNeverRaisesScore(t *testing.T) {
	t.Parallel()
	for _, cells := range []struct {
		name string
		rows []shareCell
	}{{"public", []shareCell{{"activity_need", "PRIEST", "PRIEST.holy", 0.6, 0.9, 30, false}}}, {"role", nil}} {
		c := shareConfig(t, cells.rows)
		for _, slow := range []bool{false, true} {
			for _, own := range []bool{false, true} {
				alive := healerPull(slow, true, own)
				if !own { // alone in need for a part of the pull only
					alive.Events = append(alive.Events, hurt(155000, alive, alive.Players[1], 10000))
				}
				ns := shareNight(model.RunRaid, alive, c)
				fight := playerScore(t, ns, alive.Players[0])
				best, base := fight.Tenths, part(t, fight, "activity")
				if !base.Tenths.Present || base.Tenths.V == 0 || base.Tenths.V == 1000 {
					t.Fatalf("control: %+v", base)
				}
				for at := int64(500); at < 60000; at += 5100 {
					for _, back := range []int64{0, 300, 5000, 20000} {
						f := alive
						f.Events = append(append([]model.Event{}, alive.Events...), died(100000+at, f.Players[0]))
						if back > 0 && at+back < 60000 {
							up := hurt(100000+at+back, f, f.Players[0], 10000)
							if own {
								up = hurt(100000+at+back, f, f.Players[0], 5000)
							}
							f.Events = append(f.Events, up)
						}
						name := fmt.Sprintf("%s slow=%v own=%v death=%d back=%d", cells.name, slow, own, at, back)
						row := playerScore(t, shareNight(model.RunRaid, f, c), f.Players[0])
						got := part(t, row, "activity")
						n, m := got.Evidence.Counts, base.Evidence.Counts
						if !got.Tenths.Present || got.Tenths.V > base.Tenths.V || row.Tenths.V > best.V {
							t.Fatalf("%s: activity %v fight %v, alive %v and %v", name, got.Tenths, row.Tenths, base.Tenths, best)
						}
						if n["need_ms"] != m["need_ms"] || n["need_active_ms"] > n["alive_ms"] {
							t.Fatalf("%s: %v, alive %v", name, n, m)
						}
					}
				}
			}
		}
	}
}

// Out of mana with every recovery on cooldown near the end of the pull: a
// death that cuts the dry episode under its least length must not put the
// casts made in it back into his share.
func TestDyingWhileDryNeverRaisesActivity(t *testing.T) {
	t.Parallel()
	c := shareConfig(t, nil)
	alive := shareFight(true, shareRow{"healer", "PRIEST.holy", 20000}, shareRow{"dps", "WARRIOR.fury", 60000}, shareRow{"healer", "PRIEST.holy", 40000})
	me := alive.Players[0]
	alive.Events = append(alive.Events, hurt(100001, alive, alive.Players[1], 5000), manaAt(100002, me, 50),
		castBy(100003, me, majorManaPotion), castBy(100003, me, darkRune), manaAt(157000, me, 5), castBy(157000, me, flashHeal), castBy(157600, me, flashHeal))
	was := part(t, playerScore(t, shareNight(model.RunRaid, alive, c), me), "activity")
	if was.Evidence.Counts["forced_idle_ms"] != 3000 {
		t.Fatalf("control: %+v", was)
	}
	for at := int64(157700); at < 160000; at += 100 {
		f := alive
		f.Events = append(append([]model.Event{}, alive.Events...), died(at, me))
		got := part(t, playerScore(t, shareNight(model.RunRaid, f, c), me), "activity")
		if got.Tenths.V > was.Tenths.V || got.Evidence.Counts["forced_idle_ms"] != at-157000 {
			t.Fatalf("death at %d: %+v, alive %+v", at, got, was)
		}
	}
}

// Dry with every recovery on cooldown and dead within the least length:
// nobody knows whether the stretch would have lasted, so it must not shorten
// his need time and raise the share (reviewer's case: 50.0 became 52.7).
func TestDeathInShortForcedIdleNeverRaisesActivity(t *testing.T) {
	c := shareConfig(t, nil)
	alive := shareFight(true, shareRow{"healer", "PRIEST.holy", 20000}, shareRow{"dps", "WARRIOR.fury", 60000}, shareRow{"healer", "PRIEST.holy", 40000})
	me := alive.Players[0]
	alive.Events = append(alive.Events, hurt(100001, alive, alive.Players[1], 5000), manaAt(100002, me, 50),
		castBy(100003, me, majorManaPotion), castBy(100003, me, darkRune), manaAt(150000, me, 5))
	short := alive
	short.Events = append(append([]model.Event{}, alive.Events...), manaAt(152000, me, 50))
	was := part(t, playerScore(t, shareNight(model.RunRaid, short, c), me), "activity")
	if !was.Tenths.Present || was.Evidence.Counts["forced_idle_ms"] != 0 {
		t.Fatalf("control: %+v", was)
	}
	for _, at := range []int64{150500, 152000, 152499} {
		f := alive
		f.Events = append(append([]model.Event{}, alive.Events...), died(at, me))
		got := part(t, playerScore(t, shareNight(model.RunRaid, f, c), me), "activity")
		if got.Tenths.V > was.Tenths.V || got.Evidence.Counts["forced_idle_ms"] != 0 {
			t.Errorf("death at %d: %+v, short stretch alive %+v", at, got, was)
		}
	}
	f := alive
	f.Events = append(append([]model.Event{}, alive.Events...), died(152500, me))
	if got := part(t, playerScore(t, shareNight(model.RunRaid, f, c), me), "activity"); got.Evidence.Counts["forced_idle_ms"] != 2500 {
		t.Errorf("a full least length before the death is forced idle: %+v", got)
	}
}

// Need is another player's: a healer hurt alone has nobody to heal but
// himself, and his death must not be able to end it.
func TestHealerNeedIsAnotherPlayer(t *testing.T) {
	t.Parallel()
	c := shareConfig(t, shareCells)
	f := healerPull(false, false, true)
	if n := shareParts(t, f, c)[0].Evidence.Counts; n["need_ms"] != 0 {
		t.Fatalf("his own wounds counted as need: %v", n)
	}
	f = healerPull(false, true, false)
	if n := shareParts(t, f, c)[0].Evidence.Counts; n["need_ms"] != 59999 {
		t.Fatalf("a hurt warrior is need: %v", n)
	}
}

// A dead healer's reach is his last known position.
func TestDeadHealerNeedFollowsReach(t *testing.T) {
	c := shareConfig(t, shareCells)
	at := func(ms int64, p model.Actor, x int64) model.Event {
		return model.Event{TimeMs: ms, InfoUnit: p.ID, X: model.Some(x), Y: model.Some(0)}
	}
	f := healerPull(false, true, false)
	f.Events = append(f.Events, at(100002, f.Players[0], 0), at(100003, f.Players[1], 0), died(120000, f.Players[0]), at(150000, f.Players[1], 100000))
	if n := shareParts(t, f, c)[0].Evidence.Counts; n["need_ms"] != 49999 || n["need_active_ms"] != 19999 {
		t.Fatalf("need until the warrior left his reach: %v", n)
	}
}

// Active time is measured against the whole pull, not time alive (reviewer's
// probe): active 10 s, dead 30 s, active the last 20 s is 30 of 60 seconds.
func TestActivityCountsTimeDead(t *testing.T) {
	c := shareConfig(t, shareCells)
	f := shareFight(true, shareRow{"dps", "WARRIOR.fury", 60000}, shareRow{"dps", "ROGUE.combat", 48000})
	p := f.Players[0]
	var events []model.Event
	for _, e := range f.Events {
		if e.Src.ID != p.ID || e.TimeMs < 110000 || e.TimeMs >= 140000 {
			events = append(events, e)
		}
	}
	f.Events = append(events, died(110000, p), hurt(140000, f, p, 5000))
	if a := shareParts(t, f, c)[0]; a.Tenths != model.Some(467) || a.Evidence.Counts["alive_ms"] != 30000 {
		t.Fatalf("want 46.7 for 30 of 60 seconds: %+v", a)
	}
}
