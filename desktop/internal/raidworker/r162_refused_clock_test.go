package raidworker

// Synthetic logs only. A boss pulled after a quiet stretch has no trusted
// clock. When its fight length also reaches past the run's end, the night is
// refused: NIGHT-FILE.md, AmbiguousClock in fights.go. That costs some nights
// whose clock is fine. #267 tried to publish those, and let nights through
// whose deaths are wrong. Both kinds are pinned here as refused.

import (
	"bytes"
	"context"
	"errors"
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

func (l *clockLog) died(at int64, p model.Actor) {
	l.line(at, "UNIT_DIED", append(append([]fixture.Field{"0000000000000000", "nil", "0x80000000", "0x80000000"}, fixture.Actor(p)...), "0")...)
}

// killed is a hit that leaves p at 0 health.
func (l *clockLog) killed(at int64, p model.Actor) {
	f := append(fixture.Actor(l.boss), fixture.Actor(p)...)
	f = append(f, fixture.Advanced(model.Event{InfoUnit: p.ID, HP: model.Some(0), HPMax: model.Some(10000)})...)
	l.line(at, "SWING_DAMAGE_LANDED", append(f, "100", "100", "-1", "1", "0", "0", "0", "0", "0", "0")...)
}

// sorted puts the lines written so far in the order of their stamps. Lines
// with the same stamp keep the order they were written in.
func (l *clockLog) sorted() {
	lines := bytes.SplitAfter(bytes.Clone(l.b.Bytes()), []byte{'\n'})
	stamp := func(b []byte) []byte { s, _, _ := bytes.Cut(b, []byte("  ")); return s }
	slices.SortStableFunc(lines[:len(lines)-1], func(a, b []byte) int { return bytes.Compare(stamp(a), stamp(b)) })
	l.b.Reset()
	l.b.Write(bytes.Join(lines, nil))
}

// clockNights returns the nights the worker builds, and checks that the app
// saves the same number of night files.
func clockNights(t *testing.T, raw []byte, c cfg.Config) []Analysis {
	t.Helper()
	runs := unambiguous(analyses(t, raw, c))
	pages, err := pipeline.ReadPages(bytes.NewReader(raw), nil, c, pipeline.Options{Engine: Version, PackFormats: []int{}})
	if err != nil {
		t.Fatal(err)
	}
	saved := 0
	for _, p := range pages {
		if p.Kind() != model.RunRaid {
			continue
		}
		if len(p.NightFile.Bytes) != 0 {
			saved++
		} else if p.NightFileError == "" {
			t.Error("the app names no reason for a raid night it does not save")
		}
	}
	if saved != len(runs) {
		t.Errorf("the app saves %d night files, the worker builds %d nights", saved, len(runs))
	}
	return runs
}

// Nights whose clock is fine, refused all the same: a known limit. over is the
// fight length past END minus START. An exact length, or a line after the END
// that reaches past it, is the control: the night is published.
func TestR162FineClockIsRefused(t *testing.T) {
	c, pl := d16gConfig(t), tenPlayers()
	tail := func(l *clockLog, at int64, on bool) {
		if on {
			l.line(at, "SPELL_AURA_REMOVED", append(append(fixture.Actor(pl[0]), fixture.Actor(pl[0])...), "900999", fixture.Text("Synthetic Buff"), "0x1", "BUFF")...)
		}
	}
	for _, x := range []struct {
		name string
		log  func(l *clockLog, over int64, after bool)
		// The night the fault is in, and how many bosses each night has.
		night  int
		bosses []int64
		// copyOnly: the source is fine, and only the worker's copy of it is
		// refused. Else no night of the run is published at all.
		copyOnly bool
	}{
		{"flask, then a raid on the next map", func(l *clockLog, over int64, after bool) {
			l.genPull(30000, 700001, genPull{230, 1, 5}, pl[:5], 60000)
			l.flasks(600000, pl)
			l.genPull(630000, 700002, genPull{409, 9, 10}, pl, 60000+over)
			tail(l, 690600, after)
			l.genPull(1200000, 700003, genPull{469, 9, 10}, pl, 60000)
			l.zone(1300000, 0, "Synthetic Outside", 0)
		}, 0, []int64{1, 1}, true},
		{"second boss, then another map", func(l *clockLog, over int64, after bool) {
			l.genPull(30000, 700001, genPull{409, 9, 10}, pl, 60000)
			l.genPull(230000, 700002, genPull{409, 9, 10}, pl, 60000+over)
			tail(l, 290600, after)
			l.genPull(430000, 700003, genPull{469, 9, 10}, pl, 60000)
			l.zone(630000, 0, "Synthetic Outside", 0)
		}, 0, []int64{2, 1}, false},
		{"flask, a boss, and the log ends", func(l *clockLog, over int64, after bool) {
			l.flasks(100, pl)
			l.genPull(30100, 700001, genPull{409, 9, 10}, pl, 60000+over)
			tail(l, 90700, after)
		}, 0, []int64{1}, false},
		{"two pulls on map 0", func(l *clockLog, over int64, after bool) {
			l.genPull(30000, 700001, genPull{0, 9, 10}, pl, 60000)
			l.genPull(230000, 700002, genPull{0, 9, 10}, pl, 60000+over)
			tail(l, 290600, after)
			l.zone(430000, 0, "Synthetic Outside", 0)
		}, 0, []int64{2}, true},
	} {
		for _, over := range []int64{0, 1, 500} {
			for _, after := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/over=%d/lineAfterEnd=%v", x.name, over, after), func(t *testing.T) {
					l := newClockLog(t)
					l.header(0)
					x.log(l, over, after)
					raw, refused := l.b.Bytes(), over > 0 && !after
					want := slices.Clone(x.bosses)
					if refused && !x.copyOnly {
						want = slices.Delete(want, x.night, x.night+1)
					}
					var got []int64
					runs := clockNights(t, raw, c)
					for _, r := range runs {
						got = append(got, r.Bosses)
					}
					if !slices.Equal(got, want) {
						t.Fatalf("nights with %v bosses, want %v", got, want)
					}
					for i, r := range runs {
						copied, _ := trimAndReparse(t, raw, r)
						again := analyses(t, copied, c)
						var wantErr error
						if refused && x.copyOnly && i == x.night {
							wantErr = ErrNightIdentity
							all, err := analyze(context.Background(), bytes.NewReader(copied), c, defaultMemoryBytes)
							if err != nil || len(all) != 1 || !all[0].Ambiguous {
								t.Errorf("night %d: %d nights in the copy, %v; want one with an ambiguous clock", i, len(all), err)
							}
						}
						if err := trimmedNightEquivalent(r, again); !errors.Is(err, wantErr) {
							t.Errorf("night %d copy: %v, want %v", i, err, wantErr)
						}
					}
				})
			}
		}
	}
}

// Nights whose deaths would come out wrong. In every log one player dies once.
// exact is what the log publishes with an exact fight length: the one death, or
// -1 when its death lines don't add up and the night is refused. fixed is the
// same log without its fault, and publishes the one death.
func TestR162WrongDeathsAreRefused(t *testing.T) {
	c, pl := d16gConfig(t), tenPlayers()
	hall := genPull{409, 9, 10}
	for _, x := range []struct {
		name  string
		exact int
		// least is the smallest over that reaches past the run's end. 1 ms less
		// publishes what an exact length does.
		least int64
		log   func(l *clockLog, over int64, fixed bool)
	}{
		{"trash death, then an exit stamped back to the END", -1, 1, func(l *clockLog, over int64, fixed bool) {
			l.flasks(100, pl[:1])
			l.genPull(21000, 700001, hall, pl, 60000+over)
			l.groupDamage(90000, pl[1], l.boss)
			l.killed(91000, pl[1])
			l.died(91001, pl[1])
			if fixed {
				l.zone(101000, 0, "Synthetic Outside", 0)
				return
			}
			l.zone(81000, 0, "Synthetic Outside", 0)
		}},
		{"death stamped back after a reload", -1, 3003, func(l *clockLog, over int64, fixed bool) {
			l.zone(1, 409, "Molten Core", 9)
			l.flasks(100, pl[:1])
			l.genPull(30000, 700001, hall, pl, 60000+over)
			l.killed(89000, pl[1])
			if fixed {
				l.died(89001, pl[1])
			}
			l.sorted()
			l.header(90002)
			if !fixed {
				l.died(89001, pl[1])
			}
			l.zone(93000, 409, "Molten Core", 9)
			l.line(93001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: pl[0].ID, Stats: make([]int64, 24)})...)
			l.zone(93002, 0, "Synthetic Outside", 0)
		}},
		{"one death line on both sides of a START", -1, 1, func(l *clockLog, over int64, fixed bool) {
			l.zone(1, 409, "Molten Core", 9)
			l.flasks(100, pl[:1])
			l.killed(29000, pl[1])
			l.died(30000, pl[1])
			l.genPull(30000, 700001, hall, pl, 60000+over)
			if !fixed {
				l.died(30000, pl[1])
			}
			l.sorted()
			l.zone(90000, 0, "Synthetic Outside", 0)
		}},
		{"priest killed in trash, his death line in the boss pull", 1, 1, func(l *clockLog, over int64, _ bool) {
			priest := model.Actor{ID: "Player-999-FB00000B", Name: "SampleRoster11-TestRealm", Flags: 0x514}
			l.zone(1, 409, "Molten Core", 9)
			l.flasks(100, pl[:1])
			l.line(29000, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(priest), fixture.Actor(model.Actor{})...), "10917", fixture.Text("Practice Heal"), "0x2")...)
			l.killed(30000, priest)
			l.genPull(40000, 700001, hall, pl, 60000+over)
			l.died(45000, priest)
			l.sorted()
			l.zone(100000, 0, "Synthetic Outside", 0)
		}},
	} {
		for _, over := range slices.Compact([]int64{0, x.least - 1, x.least, 5000}) {
			t.Run(fmt.Sprintf("%s/over=%d", x.name, over), func(t *testing.T) {
				l := newClockLog(t)
				l.header(0)
				x.log(l, over, false)
				runs := clockNights(t, l.b.Bytes(), c)
				if over >= x.least {
					if len(runs) != 0 {
						t.Errorf("%d nights, the first with %d deaths; want none", len(runs), nightDeaths(t, runs[0].Night.Bytes))
					}
					return
				}
				if x.exact < 0 {
					refusedForDeaths(t, l.b.Bytes(), c, 0)
					l = newClockLog(t)
					l.header(0)
					x.log(l, 0, true)
					if runs = clockNights(t, l.b.Bytes(), c); len(runs) != 1 || nightDeaths(t, runs[0].Night.Bytes) != 1 {
						t.Errorf("without the fault: %d nights, want one with 1 death", len(runs))
					}
					return
				}
				if len(runs) != 1 || nightDeaths(t, runs[0].Night.Bytes) != x.exact {
					t.Errorf("%d nights, want one with %d deaths", len(runs), x.exact)
				}
			})
		}
	}
}

// Another wrong count, refused at any fight length: START, a second death line of one player and the END are
// all stamped 20 s late, in a log whose clock never steps back. The run opens
// with a combatant line, or with a flask line as a worker's copy can. With one
// death line an exact length is published.
func TestR162DoubledDeathIsRefused(t *testing.T) {
	flask := newClockLog(t)
	flask.at = flask.at.AddDate(0, 0, -1) // the fixture's day
	flask.flasks(100, []model.Actor{flask.p})
	for _, opening := range []string{"combatant", "flask"} {
		for _, length := range []string{"60000", "60001", "60500"} {
			t.Run(opening+"/"+length, func(t *testing.T) {
				var raw []byte
				var stamps []string
				opened, ends := false, 0
				for _, l := range bytes.SplitAfter(spikedNeighbourLog(t), []byte{'\n'}) {
					switch {
					case len(l) == 0, bytes.Contains(l, []byte("19:01:41.500")), bytes.Contains(l, []byte("19:01:42.500")):
						continue
					case opening == "flask" && !opened && bytes.Contains(l, []byte(" COMBATANT_INFO,")):
						l, opened = flask.b.Bytes(), true
					case bytes.Contains(l, []byte(" ENCOUNTER_END,")):
						ends += bytes.Count(l, []byte(",60000"))
						l = bytes.Replace(l, []byte(",60000"), []byte(","+length), 1)
					case bytes.Contains(l, []byte("19:01:02.000")):
						l = shiftedLog(t, l, 19*time.Second) // the exit
					}
					raw = append(raw, l...)
					stamps = append(stamps, string(bytes.Join(bytes.Fields(l)[:2], []byte(" "))))
				}
				if opened != (opening == "flask") || ends != 1 || !slices.IsSorted(stamps) || bytes.Count(raw, []byte(" UNIT_DIED,")) != 2 {
					t.Fatalf("fixture: want two deaths and one END on a clock that never steps back: %v", stamps)
				}
				runs := clockNights(t, raw, d16gConfig(t))
				if length != "60000" {
					if len(runs) != 0 {
						t.Errorf("%d nights, the first with %d deaths; want none", len(runs), nightDeaths(t, runs[0].Night.Bytes))
					}
					return
				}
				refusedForDeaths(t, raw, d16gConfig(t), 0)
				runs = clockNights(t, withoutLastDeath(t, raw), d16gConfig(t))
				if len(runs) != 1 || nightDeaths(t, runs[0].Night.Bytes) != 1 {
					t.Errorf("one death line: %d nights, want one with 1 death", len(runs))
				}
			})
		}
	}
}
