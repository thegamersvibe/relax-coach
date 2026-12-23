package raidworker

// Review of #166 at 69e98c7, item 1: an idle /reload whose header is
// followed by two zone lines back into the same instance (300,001 and
// 301,000 ms) before the same raid pulls again. The second zone line used to
// end the wait for a player and split the run, so the trash-only half had no
// night file and the boss half lost the trash death (and, with kills before
// the break, the night was ranked as two). Invented players, never a log.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// idleReloadLog writes 10 invented players in instance 2981 (difficulty
// 242): before pulls (a trash pull when before is 0, else that many boss
// kills), each with one player death; the logger's /reload at 300,000 ms
// with zone lines back at 300,001 and 301,000 ms; then the same players
// pull one boss at 360,000 ms, a player dying deathAt ms into it; and a
// zone exit at 500,000 ms.
func idleReloadLog(t *testing.T, before int, deathAt int64) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 4, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, event string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, event, f...); err != nil {
			t.Fatal(err)
		}
	}
	header := func(ms int64) {
		line(ms, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	}
	zone := func(ms int64) { line(ms, "ZONE_CHANGE", "2981", fixture.Text("Hyjal Summit"), "242") }
	players := make([]model.Actor, 10)
	for i := range players {
		players[i] = model.Actor{ID: fmt.Sprintf("Player-999-%08X", 0xB00+i), Name: fmt.Sprintf("Reload%02d-TestRealm", i+1), Flags: 0x512}
	}
	players[0].Flags = 0x511
	death := func(ms int64, p model.Actor) {
		line(ms, "UNIT_DIED", append(append(fixture.Actor(model.Actor{}), fixture.Actor(p)...), "0")...)
	}
	// fight is 60 s of every player hitting target and target swinging
	// at the first player, a player dying dieAt ms in.
	fight := func(start int64, target model.Actor, dieAt int64, victim model.Actor) {
		for c := int64(0); c < 30; c++ {
			ms := start + 1000 + c*2000
			for i, p := range players {
				f := append(fixture.Actor(p), fixture.Actor(target)...)
				f = append(f, "900001", fixture.Text("Practice Bolt"), "0x4")
				line(ms, "SPELL_CAST_SUCCESS", f...)
				f = append(f, fixture.Advanced(model.Event{InfoUnit: target.ID, HP: model.Some(90000 - c*100), HPMax: model.Some(100000)})...)
				amount := fixture.Number(80 + int64(i)*7 + c%5)
				f = append(f, amount, amount, "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
				line(ms+1, "SPELL_DAMAGE", f...)
			}
			swing := append(fixture.Actor(target), fixture.Actor(players[0])...)
			swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
			line(ms+2, "SWING_DAMAGE_LANDED", swing...)
			if (c == 0 || dieAt >= ms-start) && dieAt < ms-start+2000 {
				death(start+dieAt, victim)
			}
		}
	}
	boss := func(start, id int64, dieAt int64, victim model.Actor) {
		keeper := model.Actor{ID: fmt.Sprintf("Creature-0-0-0-0-%d-00000001", 800000+id), Name: "Practice Keeper", Flags: 0xa48}
		line(start, "ENCOUNTER_START", fixture.Number(id), fixture.Text("Practice Keeper"), "242", "20", "2981")
		for _, p := range players {
			line(start+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
		}
		fight(start, keeper, dieAt, victim)
		line(start+62000, "ENCOUNTER_END", fixture.Number(id), fixture.Text("Practice Keeper"), "242", "20", "1", "62000")
	}
	// Hyjal encounters whose boss the max-health rule picks: no boss-unit list
	// names an NPC id the practice keeper lacks.
	practiceIDs := []int64{3337, 3338, 3343, 3344}
	header(0)
	zone(1)
	if before == 0 {
		fight(10000, model.Actor{ID: "Creature-0-0-0-0-17895-00000001", Name: "Practice Ghoul", Flags: 0xa48}, 20000, players[4])
	}
	for i := 0; i < before; i++ {
		boss(10000+int64(i)*90000, practiceIDs[i], 20000, players[4+i])
	}
	header(300000)
	zone(300001)
	zone(301000)
	boss(360000, practiceIDs[before], deathAt, players[1])
	line(500000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// rankedPlayers counts the night file's players with a night rank.
func rankedPlayers(t *testing.T, night []byte) int {
	t.Helper()
	var x struct {
		Players map[string]struct {
			Night struct {
				Rank *int64 `json:"rank"`
			} `json:"night"`
		} `json:"players"`
	}
	if err := json.Unmarshal(night, &x); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, p := range x.Players {
		if p.Night.Rank != nil {
			n++
		}
	}
	return n
}

// The reviewer's probe and its variant: the /reload joins (the same players
// pull after it), so one night holds every fight, kill and death, ranked as
// main 0a80e40 ranks it (10 players), and the worker publishes it once.
func TestIdleReloadWithRepeatedZoneLinesJoins(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before        int
		deathAt       int64
		fights, kills int64
	}{
		{"trash-then-boss", 0, 30000, 2, 1},
		{"three-kills-then-one", 3, 550, 4, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := idleReloadLog(t, tc.before, tc.deathAt)
			rr, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil {
				t.Fatal(err)
			}
			got := publishNights(t, raw)
			var desc []string
			for i, s := range rr {
				desc = append(desc, fmt.Sprintf("bosses=%d ranked=%d %+v", s.Bosses, rankedPlayers(t, s.Night.Bytes), got[i]))
			}
			if len(rr) != 1 || len(got) != 1 {
				t.Fatalf("nights=%d %v want one night", len(rr), desc)
			}
			n := got[0]
			deaths := int(tc.before) + 1
			if tc.before == 0 {
				deaths = 2
			}
			if rr[0].Bosses != tc.kills || rankedPlayers(t, rr[0].Night.Bytes) != 10 || n.source != deaths || n.draft != deaths || n.trim != nil || n.merged != 1 || n.starts != 1 || n.finis != 1 {
				t.Fatalf("%v want %d bosses, 10 ranked, %d deaths in source and draft", desc, tc.kills, deaths)
			}
			var fights struct {
				Fights []json.RawMessage `json:"fights"`
			}
			if err := json.Unmarshal(rr[0].Night.Bytes, &fights); err != nil || int64(len(fights.Fights)) != tc.fights {
				t.Fatalf("fights=%d err=%v want %d", len(fights.Fights), err, tc.fights)
			}
		})
	}
}
