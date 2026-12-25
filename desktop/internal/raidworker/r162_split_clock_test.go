package raidworker

// Synthetic logs only. buiden's review of #162 at 18dc0f30, point 1: a flask
// handed over a map split is the copy's first line. Its clock lies before the
// quiet stretch up to the pull, so the copy judged the boss START off the
// chain, and refused a night whose END carries a fight length that reaches
// past the run's last line.

import (
	"errors"
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// flasks writes one flask line per player.
func (l *clockLog) flasks(at int64, players []model.Actor) {
	for _, a := range players {
		l.line(at, "SPELL_AURA_APPLIED", append(append(fixture.Actor(a), fixture.Actor(a)...), "900101", fixture.Text("Synthetic Flask"), "0x1", "BUFF")...)
	}
}

// Not fixed here, and older than the map split: header only, two pulls on map
// 0. The run ends at the zone line after it, which the copy does not carry, so
// the second END, 1 ms short of its fight length, is the copy's last line.
// Pinned as refused; on a real map the copy carries its exit.
func TestR162MapZeroTwoPullsClockIsRefused(t *testing.T) {
	c, pl := d16gConfig(t), tenPlayers()
	for _, tc := range []struct {
		instance, over int64
		want           error
	}{{0, 1, ErrNightIdentity}, {0, 0, nil}, {409, 1, nil}} {
		l := newClockLog(t)
		l.header(0)
		l.genPull(30000, 700001, genPull{tc.instance, 9, 10}, pl, 60000)
		l.genPull(230000, 700002, genPull{tc.instance, 9, 10}, pl, 60000+tc.over)
		l.zone(430000, 0, "Synthetic Outside", 0)
		raw := l.b.Bytes()
		runs := analyses(t, raw, c)
		if len(runs) != 1 || runs[0].Bosses != 2 {
			t.Fatalf("map %d: %d analyses, want one night of two bosses", tc.instance, len(runs))
		}
		copied, _ := trimAndReparse(t, raw, runs[0])
		if err := trimmedNightEquivalent(runs[0], analyses(t, copied, c)); !errors.Is(err, tc.want) {
			t.Errorf("map %d, %d ms: %v, want %v", tc.instance, tc.over, err, tc.want)
		}
	}
}

func TestR162FlaskBeforeSplitKeepsTheBossClock(t *testing.T) {
	c, pl := d16gConfig(t), tenPlayers()
	for _, flask := range []bool{true, false} {
		for _, over := range []int64{0, 1, 500} { // the fight length beyond END minus START
			for _, after := range []bool{false, true} { // a line 10 ms after the END
				for _, zones := range []bool{false, true} { // a zone line for each raid
					t.Run(fmt.Sprintf("flask=%v/over=%d/lineAfterEnd=%v/zones=%v", flask, over, after, zones), func(t *testing.T) {
						l := newClockLog(t)
						l.header(0)
						l.genPull(30000, 700001, genPull{230, 1, 5}, pl[:5], 60000)
						if zones {
							l.zone(100000, 0, "Synthetic Outside", 0)
						}
						if flask {
							l.flasks(600000, pl)
						}
						if zones {
							l.zone(629000, 409, "Molten Core", 9)
						}
						l.genPull(630000, 700002, genPull{409, 9, 10}, pl, 60000+over)
						if after {
							l.line(690010, "SPELL_AURA_REMOVED", append(append(fixture.Actor(pl[0]), fixture.Actor(pl[0])...), "900999", fixture.Text("Synthetic Buff"), "0x1", "BUFF")...)
						}
						if zones {
							l.zone(1199000, 469, "Blackwing Lair", 9)
						}
						l.genPull(1200000, 700003, genPull{469, 9, 10}, pl, 60000)
						l.zone(1300000, 0, "Synthetic Outside", 0)
						raw := l.b.Bytes()
						runs := analyses(t, raw, c)
						if len(runs) != 2 {
							t.Fatalf("analyses=%d want the Molten Core and the Blackwing Lair night", len(runs))
						}
						for i, run := range runs {
							if flask && i == 0 && len(run.prepSeed) != len(pl) {
								t.Errorf("the Molten Core night carries %d flask lines, want %d", len(run.prepSeed), len(pl))
							}
							copied, _ := trimAndReparse(t, raw, run)
							if err := trimmedNightEquivalent(run, analyses(t, copied, c)); err != nil {
								t.Errorf("run %d: the worker refuses it: %v", i, err)
							}
						}
					})
				}
			}
		}
	}
}
