package raidworker

// Synthetic logs only. buiden's review of #162 at 18dc0f30, point 1: a flask
// handed over a map split is the copy's first line. Its clock lies before the
// quiet stretch up to the pull, so the copy's boss START is off the chain, and
// a fight length reaching past the run's last line made its clock ambiguous.

import (
	"bytes"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// flasks writes one flask line per player.
func (l *clockLog) flasks(at int64, players []model.Actor) {
	for _, a := range players {
		l.line(at, "SPELL_AURA_APPLIED", append(append(fixture.Actor(a), fixture.Actor(a)...), "900101", fixture.Text("Synthetic Flask"), "0x1", "BUFF")...)
	}
}

// refusedEverywhere: the app saves no night file and the worker builds no night.
func refusedEverywhere(t *testing.T, raw []byte, c cfg.Config) {
	t.Helper()
	if runs := unambiguous(analyses(t, raw, c)); len(runs) != 0 {
		t.Errorf("the worker builds %d nights, the first with %d deaths; want none", len(runs), nightDeaths(t, runs[0].Night.Bytes))
	}
	pages, err := pipeline.ReadPages(bytes.NewReader(raw), nil, c, pipeline.Options{Engine: Version, PackFormats: []int{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].NightFileError == "" || len(pages[0].NightFile.Bytes) != 0 {
		t.Errorf("the app has %d pages, want one refused night", len(pages))
	}
}

// Tareksoh's review of #267 at d180ac75: a fight length 1 ms past the END and
// an exit stamped at the END drop the death after it from the run. Exactly on
// time the night is published with the death.
func TestR162LostTrashDeathIsRefused(t *testing.T) {
	c, pl := d16gConfig(t), tenPlayers()
	for _, exit := range []int64{81000, 81001, 91001} {
		t.Run(fmt.Sprint("exit=", exit), func(t *testing.T) {
			l := newClockLog(t)
			l.header(0)
			l.flasks(100, pl[:1])
			l.genPull(21000, 700001, genPull{409, 9, 10}, pl, 60001)
			l.groupDamage(90000, pl[1], l.boss)
			l.groupDamage(91000, l.boss, pl[1])
			l.line(91001, "UNIT_DIED", append(append([]fixture.Field{"0000000000000000", "nil", "0x80000000", "0x80000000"}, fixture.Actor(pl[1])...), "0")...)
			l.zone(exit, 0, "Synthetic Outside", 0)
			raw := l.b.Bytes()
			if exit < 81001 {
				refusedEverywhere(t, raw, c)
				return
			}
			runs := unambiguous(analyses(t, raw, c))
			if len(runs) != 1 || nightDeaths(t, runs[0].Night.Bytes) != 1 {
				t.Fatalf("%d nights, want one with its death", len(runs))
			}
		})
	}
}

// The other fault of that review: START, a second death line of one player and
// the END all stamped 20 s late, in a log whose clock never steps back. Only
// the two deaths of one player in the pull show it. The run opens with a
// combatant line, or with a flask line as a worker's copy can.
func TestR162DoubledDeathIsRefused(t *testing.T) {
	flask := newClockLog(t)
	flask.at = flask.at.AddDate(0, 0, -1) // the fixture's day
	flask.flasks(100, []model.Actor{flask.p})
	for _, opening := range []string{"combatant", "flask"} {
		t.Run(opening, func(t *testing.T) {
			var raw []byte
			var stamps []string
			opened := false
			for _, l := range bytes.SplitAfter(spikedNeighbourLog(t), []byte{'\n'}) {
				switch {
				case len(l) == 0, bytes.Contains(l, []byte("19:01:41.500")), bytes.Contains(l, []byte("19:01:42.500")):
					continue
				case opening == "flask" && !opened && bytes.Contains(l, []byte(" COMBATANT_INFO,")):
					l, opened = flask.b.Bytes(), true
				case bytes.Contains(l, []byte(" ENCOUNTER_END,")):
					if !bytes.Contains(l, []byte(",60000")) {
						t.Fatalf("fixture: the END carries no fight length of 60000: %s", l)
					}
					l = bytes.Replace(l, []byte(",60000"), []byte(",60500"), 1)
				case bytes.Contains(l, []byte("19:01:02.000")):
					l = shiftedLog(t, l, 19*time.Second) // the exit
				}
				raw = append(raw, l...)
				stamps = append(stamps, string(bytes.Join(bytes.Fields(l)[:2], []byte(" "))))
			}
			if opened != (opening == "flask") || !slices.IsSorted(stamps) || bytes.Count(raw, []byte(" UNIT_DIED,")) != 2 {
				t.Fatalf("fixture: want two deaths on a clock that never steps back: %v", stamps)
			}
			refusedEverywhere(t, raw, d16gConfig(t))
		})
	}
}

// A raid's later boss is read as its first: two in Molten Core, then a pull on
// another map with no zone line between, and the last END is the last line
// before it. The exact length and a line after the END are controls. A player
// dies once in each boss pull.
func TestR162SecondBossKeepsItsClock(t *testing.T) {
	c, pl := d16gConfig(t), tenPlayers()
	for _, over := range []int64{0, 1, 500} {
		for _, after := range []bool{false, true} {
			for _, instance := range []int64{409, 0} {
				t.Run(fmt.Sprintf("over=%d/lineAfterEnd=%v/map=%d", over, after, instance), func(t *testing.T) {
					l := newClockLog(t)
					l.header(0)
					l.genPull(30000, 700001, genPull{instance, 9, 10}, pl, 60000+over)
					l.genPull(230000, 700002, genPull{instance, 9, 10}, pl, 60000+over)
					raw := diesInEach(t, l.b.Bytes(), pl[1], 80000, 280000)
					l.b.Reset()
					l.b.Write(raw)
					if after {
						l.line(290010, "SPELL_AURA_REMOVED", append(append(fixture.Actor(pl[0]), fixture.Actor(pl[0])...), "900999", fixture.Text("Synthetic Buff"), "0x1", "BUFF")...)
					}
					l.genPull(430000, 700003, genPull{469, 9, 10}, pl, 60000)
					l.zone(630000, 0, "Synthetic Outside", 0)
					raw = l.b.Bytes()
					runs := unambiguous(analyses(t, raw, c))
					if len(runs) != 2 || nightDeaths(t, runs[0].Night.Bytes) != 2 || runs[0].Bosses != 2 || runs[1].Bosses != 1 {
						t.Fatalf("%d nights, want one of two bosses with two deaths and one of one", len(runs))
					}
					for i, run := range runs {
						copied, _ := trimAndReparse(t, raw, run)
						if err := trimmedNightEquivalent(run, analyses(t, copied, c)); err != nil {
							t.Errorf("night %d: the worker refuses it: %v", i, err)
						}
					}
				})
			}
		}
	}
}

// diesInEach puts a death line of p before the ENCOUNTER_END after each stamp.
func diesInEach(t *testing.T, raw []byte, p model.Actor, at ...int64) []byte {
	t.Helper()
	var out []byte
	for _, l := range bytes.SplitAfter(raw, []byte{'\n'}) {
		if bytes.Contains(l, []byte("  ENCOUNTER_END,")) && len(at) > 0 {
			d := newClockLog(t)
			d.line(at[0], "UNIT_DIED", append(append([]fixture.Field{"0000000000000000", "nil", "0x80000000", "0x80000000"}, fixture.Actor(p)...), "0")...)
			out, at = append(out, d.b.Bytes()...), at[1:]
		}
		out = append(out, l...)
	}
	if len(at) != 0 {
		t.Fatalf("fixture: %d pulls without an END", len(at))
	}
	return out
}

// The flask lines a copy opens with can be 1 ms out of order. The source read
// them in the run before, so the copy must not judge its own clock by them.
func TestR162FlasksOutOfOrderBeforeSplit(t *testing.T) {
	c, pl := d16gConfig(t), tenPlayers()
	for _, second := range []int64{600000, 599999} {
		l := newClockLog(t)
		l.header(0)
		l.genPull(30000, 700001, genPull{230, 1, 5}, pl[:5], 60000)
		l.flasks(600000, pl[:1])
		l.flasks(second, pl[1:2])
		l.genPull(630000, 700002, genPull{409, 9, 10}, pl, 60001)
		l.genPull(830000, 700003, genPull{409, 9, 10}, pl, 60001)
		l.genPull(1030000, 700004, genPull{469, 9, 10}, pl, 60000)
		l.zone(1230000, 0, "Synthetic Outside", 0)
		raw := l.b.Bytes()
		runs := unambiguous(analyses(t, raw, c))
		if len(runs) != 2 || runs[0].Bosses != 2 || len(runs[0].prepSeed) != 2 {
			t.Fatalf("second flask at %d: %d nights, want the Molten Core night with two flask lines, and Blackwing Lair", second, len(runs))
		}
		for i, run := range runs {
			copied, _ := trimAndReparse(t, raw, run)
			if err := trimmedNightEquivalent(run, analyses(t, copied, c)); err != nil {
				t.Errorf("second flask at %d, night %d: the worker refuses it: %v", second, i, err)
			}
		}
	}
}

// Header only, two pulls on map 0, then outside: the copy does not carry the
// zone line that ends the run, so the second END is its last line, short of its
// fight length. Refused before #267.
func TestR162MapZeroTwoPullsKeepTheirClock(t *testing.T) {
	c, pl := d16gConfig(t), tenPlayers()
	for _, instance := range []int64{0, 409} {
		for _, over := range []int64{0, 1, 500} {
			l := newClockLog(t)
			l.header(0)
			l.genPull(30000, 700001, genPull{instance, 9, 10}, pl, 60000)
			l.genPull(230000, 700002, genPull{instance, 9, 10}, pl, 60000+over)
			l.zone(430000, 0, "Synthetic Outside", 0)
			raw := l.b.Bytes()
			runs := analyses(t, raw, c)
			if len(runs) != 1 || runs[0].Bosses != 2 {
				t.Fatalf("map %d: %d analyses, want one night of two bosses", instance, len(runs))
			}
			copied, _ := trimAndReparse(t, raw, runs[0])
			if err := trimmedNightEquivalent(runs[0], analyses(t, copied, c)); err != nil {
				t.Errorf("map %d, %d ms over: %v", instance, over, err)
			}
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
