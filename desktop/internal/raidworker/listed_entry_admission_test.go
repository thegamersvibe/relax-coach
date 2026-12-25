package raidworker

// Synthetic logs only: no real log data or identities.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// tenPlayers is a ten-member group: the logger (MINE), four PARTY members
// and five RAID members, as TestRaidObservedTenPlayersDespiteFiveMetadata.
func tenPlayers() []model.Actor {
	players := make([]model.Actor, 10)
	for i := range players {
		flags := uint32(0x514)
		if i == 0 {
			flags = 0x511
		} else if i < 5 {
			flags = 0x512
		}
		players[i] = model.Actor{ID: fmt.Sprintf("Player-999-FB%06X", i+1), Name: fmt.Sprintf("SampleRoster%02d-TestRealm", i+1), Flags: flags}
	}
	return players
}

// groupDamage writes a melee swing from src to dst.
func (l *clockLog) groupDamage(ms int64, src, dst model.Actor) {
	f := append(fixture.Actor(src), fixture.Actor(dst)...)
	f = append(f, fixture.Advanced(model.Event{InfoUnit: dst.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	f = append(f, "100", "100", "-1", "1", "0", "0", "0", "0", "0", "0")
	l.line(ms, "SWING_DAMAGE_LANDED", f...)
}

// actorsPull is a one-minute boss kill naming instance at difficulty with
// the reported group size; every one of players acts and is hit.
func (l *clockLog) actorsPull(start, id, instance, difficulty, reported int64, players []model.Actor) {
	l.line(start, "ENCOUNTER_START", fixture.Number(id), fixture.Text("Practice Keeper"), fixture.Number(difficulty), fixture.Number(reported), fixture.Number(instance))
	for _, p := range players {
		l.line(start+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
	}
	for i, p := range players {
		at := start + 2000 + int64(i)*1000
		l.groupDamage(at, p, l.boss)
		l.groupDamage(at+1, l.boss, p)
	}
	l.line(start+60000, "ENCOUNTER_END", fixture.Number(id), fixture.Text("Practice Keeper"), fixture.Number(difficulty), fixture.Number(reported), "1", "60000")
}

// actorsTrash is a trash pull (no encounter lines) in which every one of
// players acts and is hit.
func (l *clockLog) actorsTrash(start int64, players []model.Actor) {
	add := model.Actor{ID: "Creature-0-0-0-0-700100-00000002", Name: "Practice Add", Flags: 0xa48}
	for i, p := range players {
		at := start + int64(i)*1000
		l.groupDamage(at, p, add)
		l.groupDamage(at+1, add, p)
	}
	l.groupDamage(start+20000, players[0], add)
}

// fightRows counts the player-fight score rows of a page; a fight that fails
// admission has none.
func fightRows(p pipeline.Page) int {
	n := 0
	for _, rows := range [][]pipeline.PlayerView{p.Ranked, p.Provisional, p.Unscored} {
		for _, row := range rows {
			n += len(row.Fights)
		}
	}
	return n
}

func publishedBosses(t *testing.T, n pipeline.Night) []int64 {
	t.Helper()
	var doc struct {
		Fights []struct {
			EncounterID int64 `json:"encounterId"`
		} `json:"fights"`
	}
	if err := json.Unmarshal(n.File.Bytes, &doc); err != nil {
		t.Fatal(err)
	}
	var bosses []int64
	for _, f := range doc.Fights {
		if f.EncounterID != 0 {
			bosses = append(bosses, f.EncounterID)
		}
	}
	return bosses
}

func analyses(t *testing.T, raw []byte, c cfg.Config) []Analysis {
	t.Helper()
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), c)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

// Entry by boss pull alone (an open-world zone line, no zone-in) into a
// listed raid whose pull reports 5 while ten group members act: the run
// opens and the run-level guard admits it on the ten acting members, as
// with a reported 10. The pull's reported size alone must not keep the run
// from opening.
func TestListedRaidPullReportingFiveOpensRun(t *testing.T) {
	c := rules(t)
	for _, reported := range []int64{10, 5} {
		t.Run(fmt.Sprintf("reported-%d", reported), func(t *testing.T) {
			l := newClockLog(t)
			l.header(0)
			l.zone(1, 0, "Synthetic Outside", 0)
			l.actorsPull(30000, 700001, 2981, 242, reported, tenPlayers())
			l.zone(200000, 0, "Synthetic Outside", 0)
			out := readListing(t, l.b.Bytes(), c)
			if len(out.pages) != 1 {
				t.Fatalf("pages=%d want 1", len(out.pages))
			}
			if rows := fightRows(out.pages[0]); out.pages[0].Dungeon || rows != 10 {
				t.Fatalf("dungeon=%v player-fight-score-rows=%d want 10", out.pages[0].Dungeon, rows)
			}
			if len(out.nights) != 1 || out.nights[0].Kind != model.RunRaid || out.nights[0].Status != pipeline.StatusPublished {
				t.Fatalf("nights=%v want one published raid", out.kinds)
			}
		})
	}
}

// The same exit path with three Hyjal kills reporting 3, 3 and 6: the run
// opens at the first pull and keeps all three bosses, under the night id an
// explicit Hyjal zone-in gives the same pulls.
func TestListedRaidExitPathKeepsSmallReportedPulls(t *testing.T) {
	c := rules(t)
	read := func(zoneIn bool) pipeline.Night {
		l := newClockLog(t)
		l.header(0)
		if zoneIn {
			l.zone(1, 2981, "Hyjal Summit", 242)
		} else {
			l.zone(1, 0, "Synthetic Outside", 0)
		}
		for i, reported := range []int64{3, 3, 6} {
			l.actorsPull(30000+int64(i)*100000, 700001+int64(i), 2981, 242, reported, tenPlayers())
		}
		l.zone(400000, 0, "Synthetic Outside", 0)
		out := readListing(t, l.b.Bytes(), c)
		if len(out.nights) != 1 || out.nights[0].Status != pipeline.StatusPublished {
			t.Fatalf("zone-in=%v: nights=%v want one published night", zoneIn, out.kinds)
		}
		return out.nights[0]
	}
	want, got := read(true), read(false)
	if b := publishedBosses(t, got); len(b) != 3 || b[0] != 700001 || b[1] != 700002 || b[2] != 700003 {
		t.Fatalf("exit path: published bosses=%v want [700001 700002 700003]", b)
	}
	if got.File.Name != want.File.Name {
		t.Fatalf("exit path night %s, zone-in night %s: want the same id", got.File.Name, want.File.Name)
	}
}
