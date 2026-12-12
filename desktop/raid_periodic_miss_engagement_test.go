package main

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// periodicMissLog is a synthetic raid night of five players: a boss kill all
// five fight, then a boss wipe in which only the first two act. The other
// three are present (an aura falls off each), and the third also has one
// miss line of the given event against the boss.
func periodicMissLog(t *testing.T, miss string) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	write := func(after time.Duration, event string, fields ...fixture.Field) {
		at = at.Add(after)
		if err := fixture.Write(&raw, at, 3, event, fields...); err != nil {
			t.Fatal(err)
		}
	}
	players := make([]model.Actor, 5)
	for i := range players {
		players[i] = model.Actor{ID: fmt.Sprintf("Player-999-FB%06X", i+1), Name: fmt.Sprintf("Synth%d-Example", i+1), Flags: 0x514}
	}
	boss := model.Actor{ID: "Creature-0-1-99-1-424242-000001", Name: "Training Colossus", Flags: 0xa48}
	pair := func(src, dst model.Actor) []fixture.Field { return append(fixture.Actor(src), fixture.Actor(dst)...) }
	act := func(p model.Actor) {
		swing := pair(p, boss)
		for _, n := range []int64{900, 900, -1, 1, 0, 0, 0, 0, 0, 0} {
			swing = append(swing, fixture.Number(n))
		}
		write(100*time.Millisecond, "SWING_DAMAGE_LANDED", swing...)
		write(100*time.Millisecond, "SPELL_CAST_SUCCESS", append(pair(p, model.Actor{}), "900001", fixture.Text("Invented Strike"), "0x1")...)
	}
	encounter := func(success int64, body func()) {
		write(time.Minute, "ENCOUNTER_START", fixture.Number(42), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), fixture.Number(99))
		start := at
		body()
		at = start.Add(30 * time.Second)
		write(0, "ENCOUNTER_END", fixture.Number(42), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), fixture.Number(success), fixture.Number(30000))
	}
	write(0, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Training Instance"), fixture.Number(1))
	encounter(1, func() {
		for sec := 0; sec < 20; sec++ {
			for _, p := range players {
				act(p)
			}
		}
	})
	encounter(0, func() {
		for sec := 0; sec < 10; sec++ {
			for _, p := range players[:2] {
				act(p)
			}
		}
		for _, p := range players[2:] {
			write(100*time.Millisecond, "SPELL_AURA_REMOVED", append(pair(p, p), "900002", fixture.Text("Invented Drink"), "0x1", "BUFF")...)
		}
		write(100*time.Millisecond, miss, append(pair(players[2], boss), "900003", fixture.Text("Invented Dot"), "0x20", "MISS", fixture.Nil, "0")...)
	})
	write(time.Minute, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Training Outdoors"), fixture.Number(1))
	return raw.Bytes()
}

// A DoT tick that misses (SPELL_PERIODIC_MISSED) is not an own action: the
// wipe stays dropped as not engaged through the real decoder, rules and page
// (E4). A direct miss (SPELL_MISSED) is an attack and keeps the wipe.
func TestRaidPeriodicMissDoesNotEngageAWipe(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	c.Instances.Instances = []cfg.Instance{{ID: 99, Name: "Training Instance", Kind: "raid"}}
	page := func(miss string) raidPageModel {
		t.Helper()
		pages, err := readRaidPages(bytes.NewReader(periodicMissLog(t, miss)), nil, c)
		if err != nil || len(pages) != 1 {
			t.Fatalf("%s: pages=%d err=%v", miss, len(pages), err)
		}
		if len(pages[0].Parsed.Skipped) != 0 {
			t.Fatalf("%s: fixture skipped lines: %v", miss, pages[0].Parsed.Skipped)
		}
		if pages[0].Bosses != 2 || pages[0].Kills != 1 {
			t.Fatalf("%s: bosses=%d kills=%d", miss, pages[0].Bosses, pages[0].Kills)
		}
		return pages[0]
	}
	p := page("SPELL_PERIODIC_MISSED")
	if len(p.NotEngaged) != 1 || p.NotEngaged[0].Observed != 2 || p.NotEngaged[0].Present != 5 {
		t.Fatalf("periodic miss engaged the wipe: %+v", p.NotEngaged)
	}
	if d := page("SPELL_MISSED"); len(d.NotEngaged) != 0 {
		t.Fatalf("direct miss not counted: %+v", d.NotEngaged)
	}
}
