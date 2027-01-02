package raidworker

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// plainSwing is a swing in a log without advanced logging: no health.
func (l *clockLog) plainSwing(at int64, src, dst model.Actor) {
	l.line(at, "SWING_DAMAGE", append(append(fixture.Actor(src), fixture.Actor(dst)...), "100", "100", "-1", "1", "0", "0", "0", "0", "0", "0")...)
}

func (l *clockLog) castStarted(at int64, p model.Actor, spell string) {
	l.line(at, "SPELL_CAST_START", append(append(fixture.Actor(p), fixture.Actor(model.Actor{})...), fixture.Field(spell), fixture.Text("Practice Heal"), "0x2")...)
}

// What a player shows between two deaths can be one line only: a cast he
// started, his own swing, or a resurrection while the logger's /reload was not
// over yet. Each of them is a second life. With none, the night is refused, or
// the priest's new hit reads as one on his corpse.
func TestOneSignOfLifeIsEnough(t *testing.T) {
	quiet := model.Actor{ID: "Player-999-FB00000E", Name: "SampleRoster14-TestRealm", Flags: 0x514}
	twoDeaths := func(l *clockLog) {
		l.died(90000, quiet)
		l.died(280000, quiet)
	}
	reload := func(l *clockLog) {
		twoDeaths(l)
		l.header(110000)
		l.zone(112000, 409, "Molten Core", 9)
		l.line(112001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: l.p.ID, Stats: make([]int64, 24)})...)
	}
	// His second hit comes in trash, and his line after that pull.
	priest := func(l *clockLog) {
		l.cast(1000, spiritPriest, "10917")
		l.killed(50000, spiritPriest)
		l.died(65000, spiritPriest)
		for at := int64(180000); at <= 192000; at += 1000 {
			l.groupDamage(at, tenPlayers()[2], l.boss)
		}
		l.killed(190000, spiritPriest)
		l.died(205000, spiritPriest)
	}
	// The boss pull ends while he is a spirit. A late hit finds his corpse, a
	// pull of its own, and then he is revived.
	spirit := func(l *clockLog) {
		l.cast(1000, spiritPriest, "10917")
		l.died(95000, spiritPriest)
		l.died(110000, spiritPriest)
		l.killed(111000, spiritPriest)
		l.revived(113000, spiritPriest)
	}
	spiritReload := func(l *clockLog) {
		spirit(l)
		l.header(101000)
		l.castStarted(101500, spiritPriest, "10917")
		l.zone(104000, 409, "Molten Core", 9)
		l.line(104001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: l.p.ID, Stats: make([]int64, 24)})...)
	}
	for _, x := range []struct {
		name string
		want int
		log  func(l *clockLog)
	}{
		{"nothing", -1, twoDeaths},
		{"a cast he started", 2, func(l *clockLog) { twoDeaths(l); l.castStarted(265000, quiet, "20569") }},
		{"his swing", 2, func(l *clockLog) { twoDeaths(l); l.plainSwing(265000, quiet, l.boss) }},
		{"a swing at him", -1, func(l *clockLog) { twoDeaths(l); l.plainSwing(265000, l.boss, quiet) }},
		{"a /reload", -1, reload},
		{"a resurrection before the /reload's zone line", 2, func(l *clockLog) { reload(l); l.revived(111000, quiet) }},
		{"a resurrection after it", 2, func(l *clockLog) { reload(l); l.revived(113000, quiet) }},
		{"priest, a cast he started", 2, func(l *clockLog) { priest(l); l.castStarted(189100, spiritPriest, "10917") }},
		{"a priest's spirit", 1, spirit},
		{"a priest's spirit, a cast it started", 1, func(l *clockLog) { spirit(l); l.castStarted(98000, spiritPriest, "10917") }},
		{"a priest's spirit, a /reload", 1, spiritReload},
		{"a priest's spirit, its cast in a /reload", 1, func(l *clockLog) { spiritReload(l); l.cast(103000, spiritPriest, "10917") }},
		{"a priest's spirit, a buff on it in a /reload", 1, func(l *clockLog) { spiritReload(l); l.buffed(103000, spiritPriest) }},
	} {
		t.Run(x.name, func(t *testing.T) {
			l, pl := newClockLog(t), tenPlayers()
			l.header(0)
			l.zone(1, 409, "Molten Core", 9)
			l.flasks(100, pl[:1])
			l.genPull(40000, 700001, genPull{409, 9, 10}, pl, 60000)
			l.genPull(240000, 700001, genPull{409, 9, 10}, pl, 60000)
			x.log(l)
			l.sorted()
			l.zone(316000, 0, "Synthetic Outside", 0)
			settled(t, l.b.Bytes(), x.want)
		})
	}
}
