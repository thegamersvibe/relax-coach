package raidworker

// Synthetic logs only. buiden's #162 re-review of 0b3bcb3f, and the rule that
// closes it: a run no zone line names has one map, the map of its first pull;
// a pull on any other map ends it, listed or not, and is then read as if the
// earlier run were not in the log.

import (
	"errors"
	"slices"
	"testing"
)

func warden(l *clockLog, at int64) { l.wardenPull(at) }

// quiet leaves a pull's place in the log empty.
func quiet(*clockLog, int64) {}

// r162HeaderLog is r162Log without the first zone line.
func r162HeaderLog(t *testing.T, pulls ...func(l *clockLog, at int64)) []byte {
	l := newClockLog(t)
	l.header(0)
	at := int64(30000)
	for _, pull := range pulls {
		pull(l, at)
		at += 200000
	}
	l.zone(at, 0, "Synthetic Outside", 0)
	return l.b.Bytes()
}

// Log 1: the open world, a Molten Core boss with 5, then an outdoor boss
// reporting 40. The outdoor pull ends the farm and adds nothing to it.
// (0b3bcb3f: a raid night with both bosses, 4 ranked.)
func TestR162SmallFarmThenOutdoorBossIsNoRaid(t *testing.T) {
	raw := r162Log(t, boss(700001, 409, 9, 5, tenPlayers()[:5]), warden)
	if o := r162Read(t, raw); len(o.raidBosses) != 0 || len(o.files) != 0 || o.analyses != 0 {
		t.Fatalf("%v; want no raid night, no night file, no analysis", o)
	}
}

// The same with no zone line at all: only the night the outdoor boss gives
// alone (as main does), without the Molten Core boss.
func TestR162SmallFarmThenOutdoorBossHeaderOnly(t *testing.T) {
	got := r162Read(t, r162HeaderLog(t, boss(700001, 409, 9, 5, tenPlayers()[:5]), warden))
	alone := r162Read(t, r162HeaderLog(t, quiet, warden))
	if len(alone.raidBosses) != 1 || !slices.EqualFunc(got.raidBosses, alone.raidBosses, slices.Equal) ||
		!slices.Equal(got.files, alone.files) || got.analyses != alone.analyses || slices.Max(got.raidRanked) != 0 {
		t.Fatalf("got %v; the outdoor boss alone gives %v", got, alone)
	}
}

// Log 2: a header, a small dungeon pull, then ten players in Blackrock Spire
// (229, unlisted): the raid night survives with its ten ranks, in the app
// and published by the worker. (0b3bcb3f: a dungeon file, no analysis.)
func TestR162SmallDungeonThenBlackrockSpireKeepsTheRaid(t *testing.T) {
	pl := tenPlayers()
	for name, first := range map[string]func(*clockLog, int64){
		"blackrock-depths-5": boss(700001, 230, 1, 5, pl[:5]),
		"shadowfang-keep-3":  boss(700001, 33, 1, 3, pl[:3]),
	} {
		t.Run(name, func(t *testing.T) {
			raw := r162HeaderLog(t, first, boss(700002, 229, 1, 10, pl))
			o := r162Read(t, raw)
			if len(o.raidBosses) != 1 || !slices.Equal(o.raidBosses[0], []int64{700002}) || !slices.Contains(o.raidRanked, 10) || o.analyses != 1 || o.dungeons != 1 {
				t.Fatalf("%v; want one raid night of boss 700002, 10 ranked, 1 analysis, and the dungeon's page", o)
			}
			if got := r162Deliver(t, raw); !slices.Equal(got, []r162Published{{1, 10}}) {
				t.Fatalf("published %v", got)
			}
		})
	}
}

// What stays: a zone line names a small listed dungeon and a ten-player raid
// follows with no zone line of its own. The run keeps the zone line's map.
func TestR162ZoneNamedDungeonKeepsLaterRaidPull(t *testing.T) {
	for _, next := range []int64{229, 409} {
		l := newClockLog(t)
		l.header(0)
		l.zone(1, 33, "Shadowfang Keep", 1)
		l.actorsPull(30000, 700001, 33, 1, 5, tenPlayers()[:5])
		l.actorsPull(230000, 700002, next, 9, 10, tenPlayers())
		l.zone(430000, 0, "Synthetic Outside", 0)
		if o := r162Read(t, l.b.Bytes()); len(o.raidBosses) != 0 || o.dungeons != 1 || o.analyses != 0 {
			t.Fatalf("then %d: %v; want one dungeon page only", next, o)
		}
	}
}

// Already on main: header only, a run on map 0 that ends in trash. The copy
// reads the trash differently and the worker refuses the night. Pinned as
// refused, not fixed here.
func TestR162MapZeroRunEndingInTrashIsRefused(t *testing.T) {
	pl := tenPlayers()
	raw := r162HeaderLog(t, boss(700001, 409, 9, 10, pl), trash(pl), boss(700002, 0, 1, 10, pl), trash(pl))
	runs := analyses(t, raw, rules(t))
	if len(runs) != 2 {
		t.Fatalf("analyses=%d want 2", len(runs))
	}
	for i, want := range []error{nil, ErrTrimDifference} {
		_, re := trimAndReparse(t, raw, runs[i])
		if err := trimmedNightEquivalent(runs[i], re); !errors.Is(err, want) {
			t.Errorf("run %d: %v, want %v", i, err, want)
		}
	}
}

// The worker's scan follows the map of the last pull, not the first: after a
// header, a listed pull and a map 0 pull, open-world map lines (an id,
// difficulty 0) open runs of their own. A scan still on the listed map would
// drop the second map line from the copy and refuse that night.
func TestR162CopyFollowsTheLastPullsMap(t *testing.T) {
	pl := tenPlayers()
	l := newClockLog(t)
	l.header(0)
	l.actorsPull(30000, 700001, 2981, 242, 10, pl)
	l.actorsPull(230000, 700002, 0, 1, 10, pl)
	l.zone(400000, 530, "Synthetic Continent", 0)
	l.actorsPull(401000, 700003, 530, 1, 10, pl)
	l.zone(470000, 571, "Synthetic Continent Two", 0)
	l.actorsPull(530000, 700004, 409, 9, 10, pl)
	l.zone(730000, 0, "Synthetic Outside", 0)
	raw := l.b.Bytes()
	runs := analyses(t, raw, rules(t))
	if len(runs) != 4 {
		t.Fatalf("analyses=%d want 4", len(runs))
	}
	for i, run := range runs {
		_, re := trimAndReparse(t, raw, run)
		if err := trimmedNightEquivalent(run, re); err != nil {
			t.Errorf("run %d: the worker refuses it: %v", i, err)
		}
	}
}

// 20 December, a real zone line: the raid left with map 1 and still the
// raid's difficulty (243), and was back 173 s later. The decoder reads map 1
// as outside at any difficulty, so this is an exit like any other: back within
// 30 minutes it is the same night, and a flask drunk out there counts.
func TestR162OpenWorldMapWithRaidDifficulty(t *testing.T) {
	const (
		a0 = "flask met 0 missing 1, Preparation 50.0"
		a1 = "flask met 1 missing 0, Preparation 75.0"
		b0 = "flask met 0 missing 1, Preparation 25.0"
		b1 = "flask met 1 missing 0, Preparation 50.0"
	)
	for _, tc := range []struct {
		name, steps string
		want        []string
	}{
		{"back by its zone line", "A z A2", []string{a0 + " | " + a0}},
		{"back by its zone line, nothing pulled after", "A z A0", []string{a0}},
		{"flask on the map", "A z f A2", []string{a0 + " | " + a1}},
		{"flask after the way back", "A z A0 f P2", []string{a0 + " | " + a1}},
		{"back by a pull alone", "A z P2", []string{a0 + " | " + a0}},
		{"raid entered by its pull, back by its zone line", "0 P1 z A2", []string{a0 + " | " + a0}},
		{"raid entered by its pull, back by a pull alone", "0 P1 z P2", []string{a0 + " | " + a0}},
		{"header, raid pull, back by a pull alone", "P1 z P2", []string{a0 + " | " + a0}},
		{"another raid after it", "A z B", []string{a0, b0}},
		{"flask on the map, then another raid", "A z f B", []string{a0, b1}},
		{"entered by pulls, another raid after it", "0 P1 z PB", []string{a0, b0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b1TrimEveryRun(t, flaskWire(t, tc.steps), d16gConfig(t), tc.steps, tc.want)
		})
	}
}

// An unlisted first map splits too: 229 with ten, then Molten Core with ten,
// are two raid nights (main: one).
func TestR162UnlistedFirstMapSplits(t *testing.T) {
	pl := tenPlayers()
	o := r162Read(t, r162HeaderLog(t, boss(700001, 229, 1, 10, pl), boss(700002, 409, 9, 10, pl)))
	if len(o.raidBosses) != 2 || !slices.Equal(o.raidBosses[0], []int64{700001}) || !slices.Equal(o.raidBosses[1], []int64{700002}) || o.analyses != 2 {
		t.Fatalf("%v; want two raid nights, 700001 and 700002", o)
	}
}

// Hyjal, outside, Shadowfang Keep, Hyjal again, no zone line for the last
// two: two raid nights (main: one).
func TestR162RaidDungeonRaidIsTwoNights(t *testing.T) {
	pl := tenPlayers()
	l := newClockLog(t)
	l.header(0)
	l.zone(1, 2981, "Hyjal Summit", 242)
	l.actorsPull(30000, 700001, 2981, 242, 10, pl)
	l.zone(200000, 0, "Synthetic Outside", 0)
	l.actorsPull(230000, 700002, 33, 1, 3, pl[:3])
	l.actorsPull(430000, 700003, 2981, 242, 10, pl)
	l.zone(630000, 0, "Synthetic Outside", 0)
	if o := r162Read(t, l.b.Bytes()); len(o.raidBosses) != 2 || o.dungeons != 1 || o.analyses != 2 {
		t.Fatalf("%v; want two raid nights and one dungeon page", o)
	}
}
