package raidworker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// spiritPriest is a player no other test log has: a priest by his casts.
var spiritPriest = model.Actor{ID: "Player-999-FB00000B", Name: "SampleRoster11-TestRealm", Flags: 0x514}

func (l *clockLog) cast(at int64, p model.Actor, spell string) {
	l.line(at, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(p), fixture.Actor(model.Actor{})...), fixture.Field(spell), fixture.Text("Practice Heal"), "0x2")...)
}

func (l *clockLog) revived(at int64, p model.Actor) {
	l.line(at, "SPELL_RESURRECT", append(append(fixture.Actor(l.p), fixture.Actor(p)...), "900102", fixture.Text("Practice Rebirth"), "0x8")...)
}

func (l *clockLog) buffed(at int64, p model.Actor) {
	l.line(at, "SPELL_AURA_APPLIED", append(append(fixture.Actor(l.p), fixture.Actor(p)...), "900103", fixture.Text("Practice Shield"), "0x2", "BUFF")...)
}

// raidNight is one raid with a boss pull from 40 s to 100 s. events writes the
// lines under test; they are put in stamp order, and tail follows as written.
func raidNight(t *testing.T, over int64, events, tail func(l *clockLog)) []byte {
	t.Helper()
	l, pl := newClockLog(t), tenPlayers()
	l.header(0)
	l.zone(1, 409, "Molten Core", 9)
	l.flasks(100, pl[:1])
	l.cast(1000, spiritPriest, "10917")
	l.groupDamage(20000, pl[2], l.boss)
	l.groupDamage(20001, l.boss, spiritPriest)
	l.genPull(40000, 700001, genPull{409, 9, 10}, pl, 60000+over)
	events(l)
	l.sorted()
	if tail != nil {
		tail(l)
	}
	l.zone(116000, 0, "Synthetic Outside", 0)
	return l.b.Bytes()
}

type nightDeath struct {
	AtMs    int64  `json:"atMs"`
	FightID string `json:"fightId"`
}

// settled checks that app and worker publish want deaths for each night of
// raw, or refuse it (-1), that every published night equals its trimmed copy.
func settled(t *testing.T, raw []byte, want ...int) []Analysis {
	t.Helper()
	c := rules(t)
	runs := clockNights(t, raw, c)
	var got []int
	for _, r := range runs {
		got = append(got, nightDeaths(t, r.Night.Bytes))
		copied, _ := trimAndReparse(t, raw, r)
		if err := trimmedNightEquivalent(r, analyses(t, copied, c)); err != nil {
			t.Errorf("the trimmed copy differs: %v", err)
		}
	}
	published := slices.DeleteFunc(slices.Clone(want), func(n int) bool { return n < 0 })
	if !slices.Equal(got, published) {
		t.Errorf("nights with %v deaths, want %v (-1 = refused)", got, want)
	}
	return runs
}

// Every death line in a run is one published death, or is left out for a named
// reason; else the night is refused.
func TestEveryDeathCountsOnce(t *testing.T) {
	warrior := tenPlayers()[1]
	healthy := func(l *clockLog, at int64, p model.Actor) { l.groupDamage(at, l.boss, p) }
	for _, x := range []struct {
		name string
		over int64
		want int
		log  func(l *clockLog)
	}{
		// A priest's killing hit with no death line (issue 274): a fight length
		// past the END's own stamp must not push him out of his spirit's time.
		{"priest's hit 14.6 s before the END, exact length", 0, 1, func(l *clockLog) { l.killed(85400, spiritPriest) }},
		{"priest's hit 14.6 s before the END, length 901 ms too long", 901, 1, func(l *clockLog) { l.killed(85400, spiritPriest) }},
		{"priest's hit 14.6 s before the END, length 1000 ms too long", 1000, 1, func(l *clockLog) { l.killed(85400, spiritPriest) }},
		{"priest's hit 15.5 s before the END", 1000, 1, func(l *clockLog) { l.killed(84500, spiritPriest) }},
		{"priest's hit 15.501 s before the END, no line", 1000, 0, func(l *clockLog) { l.killed(84499, spiritPriest) }},

		// Across two pulls.
		{"priest killed in trash, his line in the boss pull", 0, 1, func(l *clockLog) { l.killed(35000, spiritPriest); l.died(45000, spiritPriest) }},
		{"priest's line in trash, his spirit's in the boss pull", 0, 1, func(l *clockLog) {
			l.killed(35000, spiritPriest)
			l.died(35010, spiritPriest)
			l.died(45000, spiritPriest)
		}},
		{"priest's spirit acts in the boss pull", 0, 1, func(l *clockLog) {
			l.killed(35000, spiritPriest)
			l.died(35010, spiritPriest)
			l.cast(42000, spiritPriest, "10917")
			healthy(l, 42500, spiritPriest)
			l.buffed(43000, spiritPriest)
			l.died(45000, spiritPriest)
		}},
		{"priest's spirit over in the boss pull, then he dies again", 0, 2, func(l *clockLog) {
			l.killed(35000, spiritPriest)
			l.died(45000, spiritPriest)
			healthy(l, 47000, spiritPriest)
			l.killed(48000, spiritPriest)
			l.died(48010, spiritPriest)
		}},
		{"priest resurrected between his lines", 0, 2, func(l *clockLog) {
			l.killed(35000, spiritPriest)
			l.died(35010, spiritPriest)
			l.revived(42000, spiritPriest)
			l.killed(44990, spiritPriest)
			l.died(45000, spiritPriest)
		}},
		{"a player's line on both sides of the START", 0, -1, func(l *clockLog) {
			l.killed(39000, warrior)
			l.died(39010, warrior)
			l.died(41000, warrior) // his first cast of the pull comes at 42999
		}},

		// Two lines in one pull.
		{"priest's two lines 15.5 s apart", 0, 1, func(l *clockLog) {
			l.killed(50000, spiritPriest)
			l.died(50000, spiritPriest)
			l.died(65500, spiritPriest)
		}},
		{"priest's two lines 15.501 s apart", 0, -1, func(l *clockLog) {
			l.killed(50000, spiritPriest)
			l.died(50000, spiritPriest)
			l.died(65501, spiritPriest)
		}},
		{"priest with health after his spirit's time", 0, 2, func(l *clockLog) {
			l.killed(50000, spiritPriest)
			l.died(50000, spiritPriest)
			healthy(l, 65501, spiritPriest)
			l.died(70000, spiritPriest)
		}},
		{"priest with health in his spirit's time only", 0, -1, func(l *clockLog) {
			l.killed(50000, spiritPriest)
			l.died(50000, spiritPriest)
			healthy(l, 65500, spiritPriest)
			l.died(70000, spiritPriest)
		}},
		{"two lines, nothing between", 0, -1, func(l *clockLog) { l.killed(50000, warrior); l.died(50010, warrior); l.died(58510, warrior) }},
		{"two lines, health at once after the first", 0, -1, func(l *clockLog) {
			l.killed(50000, warrior)
			l.died(50010, warrior)
			healthy(l, 50509, warrior)
			l.died(58510, warrior)
		}},
		// Each sign of life alone is a second life. Standing up need not leave
		// a resurrection line.
		{"two lines, health between", 0, 2, func(l *clockLog) {
			l.killed(50000, warrior)
			l.died(50010, warrior)
			healthy(l, 50510, warrior)
			l.died(58510, warrior)
		}},
		{"two lines, a cast between", 0, 2, func(l *clockLog) {
			l.killed(50000, warrior)
			l.died(50010, warrior)
			l.cast(54000, warrior, "20569")
			l.died(58510, warrior)
		}},
		{"two lines, a buff between", 0, 2, func(l *clockLog) {
			l.killed(50000, warrior)
			l.died(50010, warrior)
			l.buffed(54000, warrior)
			l.died(58510, warrior)
		}},
		{"two lines, a resurrection between", 0, 2, func(l *clockLog) {
			l.killed(50000, warrior)
			l.died(50010, warrior)
			l.revived(54000, warrior)
			l.died(58510, warrior)
		}},
		{"two lines, a second killing hit", 0, 2, func(l *clockLog) {
			l.killed(50000, warrior)
			l.died(50010, warrior)
			l.killed(58500, warrior)
			l.died(58510, warrior)
		}},
		// He can come back alive while the logger is outside.
		{"two lines, a cast while the logger is outside", 0, 2, func(l *clockLog) {
			l.killed(99000, warrior)
			l.died(99010, warrior)
			l.zone(101000, 0, "Synthetic Outside", 0)
			l.cast(102000, warrior, "20569")
			l.zone(103000, 409, "Molten Core", 9)
			l.groupDamage(103500, tenPlayers()[2], l.boss)
			l.died(104000, warrior)
		}},
		{"two lines, nothing while the logger is outside", 0, -1, func(l *clockLog) {
			l.killed(99000, warrior)
			l.died(99010, warrior)
			l.zone(101000, 0, "Synthetic Outside", 0)
			l.zone(103000, 409, "Molten Core", 9)
			l.groupDamage(103500, tenPlayers()[2], l.boss)
			l.died(104000, warrior)
		}},
		{"a player seen only in his death line", 0, 1, func(l *clockLog) {
			l.died(50010, model.Actor{ID: "Player-999-FB00000C", Name: "SampleRoster12-TestRealm", Flags: 0x514})
		}},
		{"one line", 0, 1, func(l *clockLog) { l.killed(50000, warrior); l.died(50010, warrior) }},
		{"two players", 0, 2, func(l *clockLog) {
			l.killed(50000, warrior)
			l.died(50010, warrior)
			l.killed(50000, spiritPriest)
			l.died(65000, spiritPriest)
		}},
	} {
		t.Run(x.name, func(t *testing.T) { settled(t, raidNight(t, x.over, x.log, nil), x.want) })
	}
}

// A death stamped inside the pull, but written after the /reload that closed
// it: no pull reads the line, so the night would miss it.
func TestDeathNoPullReadRefusesTheNight(t *testing.T) {
	p := tenPlayers()[1]
	hit := func(l *clockLog) { l.killed(99000, p) }
	raw := func(at int64) []byte {
		return raidNight(t, 0, hit, func(l *clockLog) {
			l.header(100002)
			l.died(at, p)
			l.zone(103000, 409, "Molten Core", 9)
			l.line(103001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: l.p.ID, Stats: make([]int64, 24)})...)
		})
	}
	refusedForDeaths(t, raw(99001), rules(t), 0)
}

// A late line elsewhere in the pull (written after younger ones) moves every
// position once the lines are sorted by time. The priest's spirit line, his
// death row and every player's parts stay those of the log with that line in
// its place.
func TestLateLineMovesNoDeathMark(t *testing.T) {
	pl := tenPlayers()
	log := func(late bool) []byte {
		l := newClockLog(t)
		l.header(0)
		l.zone(1, 409, "Molten Core", 9)
		l.flasks(100, pl[:1])
		l.cast(1000, spiritPriest, "10917")
		l.groupDamage(20000, pl[2], l.boss)
		l.groupDamage(20001, l.boss, spiritPriest)
		l.killed(35000, spiritPriest)
		l.died(35010, spiritPriest)
		l.genPull(40000, 700001, genPull{409, 9, 10}, pl, 60000)
		l.cast(44000, spiritPriest, "10917") // his spirit still casts
		l.died(45000, spiritPriest)
		l.revived(60000, spiritPriest)
		l.groupDamage(61000, l.boss, spiritPriest)
		l.killed(70000, spiritPriest)
		l.died(70010, spiritPriest)
		if !late {
			l.cast(42500, pl[3], "20569")
		}
		l.sorted()
		if late { // right behind the spirit's line
			var line clockLog = *newClockLog(t)
			line.cast(42500, pl[3], "20569")
			at := bytes.Index(l.b.Bytes(), []byte("19:00:45.0000  UNIT_DIED"))
			if at < 0 {
				t.Fatal("fixture: no spirit line")
			}
			b := bytes.Clone(l.b.Bytes())
			at += bytes.IndexByte(b[at:], '\n') + 1
			l.b.Reset()
			l.b.Write(bytes.Join([][]byte{b[:at], line.b.Bytes(), b[at:]}, nil))
		}
		l.zone(116000, 0, "Synthetic Outside", 0)
		return l.b.Bytes()
	}
	type player struct {
		Deaths []nightDeath
		Fights map[string]struct{ Parts map[string]any }
		Night  any
	}
	read := func(raw []byte) map[string]player {
		runs := settled(t, raw, 2)
		if len(runs) != 1 {
			t.Fatal("no night")
		}
		var n struct{ Players map[string]player }
		if err := json.Unmarshal(runs[0].Night.Bytes, &n); err != nil {
			t.Fatal(err)
		}
		return n.Players
	}
	sorted, late := read(log(false)), read(log(true))
	if len(sorted) < 10 {
		t.Fatalf("fixture: %d players", len(sorted))
	}
	for name, want := range sorted {
		if strings.Contains(name, "Roster11") && (len(want.Deaths) != 2 || len(want.Fights) == 0) {
			t.Errorf("fixture: the priest has %d deaths, %d scored pulls", len(want.Deaths), len(want.Fights))
		}
		got := late[name]
		for i := range min(len(want.Deaths), len(got.Deaths)) {
			if want.Deaths[i].AtMs != got.Deaths[i].AtMs {
				t.Errorf("%s: deaths %v, want %v", name, got.Deaths, want.Deaths)
			}
		}
		if len(got.Fights) != len(want.Fights) || len(got.Deaths) != len(want.Deaths) {
			t.Fatalf("%s: %d fights and %d deaths, want %d and %d", name, len(got.Fights), len(got.Deaths), len(want.Fights), len(want.Deaths))
		}
		for i, f := range want.Fights {
			for _, part := range []string{"mana", "mechanics"} {
				if !reflect.DeepEqual(got.Fights[i].Parts[part], f.Parts[part]) {
					t.Errorf("%s, fight %s, %s: %v, want %v", name, i, part, got.Fights[i].Parts[part], f.Parts[part])
				}
			}
		}
		if !reflect.DeepEqual(got.Night, want.Night) {
			t.Errorf("%s: night %v, want %v", name, got.Night, want.Night)
		}
	}
}

// The log browser reads its fights back from the store (gob): its deaths are
// the night file's, each with the hit that killed him in its recap.
func TestBrowserDeathsAreTheNightFiles(t *testing.T) {
	raw := raidNight(t, 0, func(l *clockLog) {
		l.killed(35000, spiritPriest)
		l.died(45000, spiritPriest)
		l.revived(60000, spiritPriest)
		l.groupDamage(61000, l.boss, spiritPriest)
		l.killed(70000, spiritPriest)
		l.died(80000, spiritPriest)
	}, nil)
	runs := settled(t, raw, 2)
	if len(runs) != 1 {
		t.Fatal("no night")
	}
	var n struct {
		Fights  []struct{ ID string }
		Players map[string]struct{ Deaths []nightDeath }
	}
	if err := json.Unmarshal(runs[0].Night.Bytes, &n); err != nil {
		t.Fatal(err)
	}
	night := 0
	for _, p := range n.Players {
		night += len(p.Deaths)
	}
	browser, recaps := 0, 0
	for _, part := range formatTwoOnly(t, raw).Parts {
		if !strings.Contains(part.Path, "fight-") {
			continue
		}
		var s struct {
			Deaths []struct {
				Recap []map[string]any `json:"recap"`
			} `json:"deaths"`
		}
		if err := json.Unmarshal(gunzipAll(t, part.Gzip), &s); err != nil {
			t.Fatal(err)
		}
		for _, d := range s.Deaths {
			browser++
			if len(d.Recap) > 0 && fmt.Sprint(d.Recap[len(d.Recap)-1]["hp"]) != "" {
				recaps++
			}
		}
	}
	if night != 2 || browser != night || recaps != night {
		t.Errorf("night file %d deaths, browser %d with %d recaps; want 2 each", night, browser, recaps)
	}
}

// The log shows him to be a priest only in the boss pull, by his talents. His
// death is one on both sides of its START and END, and a prep report that
// knows better changes nothing (the worker has none).
func TestPriestKnownInOnePullOnly(t *testing.T) {
	pl := tenPlayers()
	unknown := model.Actor{ID: "Player-999-FB00000D", Name: "SampleRoster13-TestRealm", Flags: 0x514}
	for _, x := range []struct {
		name      string
		hit, line int64
	}{
		{"killed in trash, his line in the boss pull", 35000, 50000},
		{"killed in the boss pull, his line in trash", 97000, 112000},
		{"both in trash", 20100, 35100},
		{"both in the boss pull", 50000, 65000},
	} {
		t.Run(x.name, func(t *testing.T) {
			settled(t, raidNight(t, 0, func(l *clockLog) {
				l.line(40001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: unknown.ID, Stats: make([]int64, 24), Talents: [][3]int64{{105853, 1, 5}, {105863, 1, 5}}})...)
				for at := int64(22000); at < 116000; at += 2000 {
					if at < 38000 || at > 103000 {
						l.groupDamage(at, pl[3], l.boss)
					}
				}
				l.killed(x.hit, unknown)
				l.died(x.line, unknown)
			}, nil), 1)
		})
	}
}

// Nothing of a raid reaches the next one: the priest's spirit ends in the next
// raid, whose trimmed copy does not know the first. Read there, the line is a
// death, in the whole log as in the copy.
func TestNoDeathCrossesIntoTheNextRaid(t *testing.T) {
	for _, second := range []int64{101000, 105000, 110000} {
		t.Run(fmt.Sprint(second), func(t *testing.T) {
			l, pl := newClockLog(t), tenPlayers()
			l.header(0)
			l.zone(1, 409, "Molten Core", 9)
			l.flasks(100, pl[:1])
			l.cast(1000, spiritPriest, "10917")
			l.killed(35000, spiritPriest)
			l.died(35010, spiritPriest)
			l.genPull(40000, 700001, genPull{409, 9, 10}, pl, 60000)
			l.died(45000, spiritPriest) // the same death
			l.revived(60000, spiritPriest)
			l.groupDamage(61000, l.boss, spiritPriest)
			l.killed(99000, spiritPriest)
			l.died(99010, spiritPriest)
			l.sorted()
			l.zone(100100, 469, "Synthetic Lair", 9)
			l.genPull(100500, 700002, genPull{469, 9, 10}, pl, 60000)
			l.cast(100600, spiritPriest, "10917")
			l.died(second, spiritPriest)
			l.sorted()
			l.zone(170000, 0, "Synthetic Outside", 0)
			settled(t, l.b.Bytes(), 2, 1)
		})
	}
}
