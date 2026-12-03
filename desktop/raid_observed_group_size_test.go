package main

// Synthetic decoder/page regression. No real log data or identities.
import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestRaidObservedTenPlayersDespiteFiveMetadata(t *testing.T) {
	for _, reported := range []int64{10, 5} {
		t.Run(fmt.Sprintf("reported-%d-observed-10", reported), func(t *testing.T) {
			c, err := raidConfig()
			if err != nil {
				t.Fatal(err)
			}
			var raw bytes.Buffer
			at := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
			write := func(when time.Time, event string, fields ...fixture.Field) {
				t.Helper()
				if err := fixture.Write(&raw, when, 4, event, fields...); err != nil {
					t.Fatal(err)
				}
			}
			write(at, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Synthetic Instance"), fixture.Number(1))
			write(at.Add(time.Second), "ENCOUNTER_START", fixture.Number(424242), fixture.Text("Synthetic Construct"), fixture.Number(1), fixture.Number(reported), fixture.Number(99))
			boss := model.Actor{ID: "Creature-0-1-99-1-424242-00000001", Name: "Synthetic Construct", Flags: 0xa48}
			players := make([]model.Actor, 10)
			for i := range players {
				flags := uint32(0x514) // five RAID members
				if i == 0 {
					flags = 0x511
				} else if i < 5 {
					flags = 0x512
				} // one MINE + four PARTY
				players[i] = model.Actor{ID: fmt.Sprintf("Player-9999-%08X", i+1), Name: fmt.Sprintf("SyntheticRoster%02d-Example", i+1), Flags: flags}
				write(at.Add(time.Second), "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: players[i].ID})...)
			}
			damage := func(when time.Time, src, dst model.Actor) {
				fields := append(fixture.Actor(src), fixture.Actor(dst)...)
				fields = append(fields, fixture.Advanced(model.Event{InfoUnit: dst.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
				for _, v := range []int64{100, 100, -1, 1, 0, 0, 0, 0, 0, 0} {
					fields = append(fields, fixture.Number(v))
				}
				write(when, "SWING_DAMAGE_LANDED", fields...)
			}
			for i, p := range players {
				damage(at.Add(time.Duration(i+2)*time.Second), p, boss)
				damage(at.Add(time.Duration(i+2)*time.Second+time.Millisecond), boss, p)
			}
			write(at.Add(61*time.Second), "ENCOUNTER_END", fixture.Number(424242), fixture.Text("Synthetic Construct"), fixture.Number(1), fixture.Number(reported), fixture.Number(1), fixture.Number(60000))
			write(at.Add(70*time.Second), "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
			var parsed logfmt.ParseReport
			acting := map[string]bool{}
			affiliation := map[uint32]map[string]bool{}
			for e := range logfmt.Decode(bytes.NewReader(raw.Bytes()), &parsed) {
				if e.Kind == model.Damage {
					for _, a := range []model.Actor{e.Src, e.Dst} {
						if len(a.ID) > 7 && a.ID[:7] == "Player-" {
							acting[a.ID] = true
							k := a.Flags & 15
							if affiliation[k] == nil {
								affiliation[k] = map[string]bool{}
							}
							affiliation[k][a.ID] = true
						}
					}
				}
			}
			skipped := int64(0)
			for _, n := range parsed.Skipped {
				skipped += n
			}
			if skipped != 0 || len(acting) != 10 || len(affiliation[1]) != 1 || len(affiliation[2]) != 4 || len(affiliation[4]) != 5 {
				t.Fatalf("invalid synthetic setup: refused=%d acting=%d", skipped, len(acting))
			}
			pages, err := readRaidPages(bytes.NewReader(raw.Bytes()), nil, c)
			if err != nil || len(pages) != 1 {
				t.Fatalf("pipeline failure: pages=%d err=%v", len(pages), err)
			}
			page := pages[0]
			if page.Players != 10 || page.Bosses != 1 || page.Kills != 1 {
				t.Fatalf("fixture not retained: roster=%d bosses=%d kills=%d", page.Players, page.Bosses, page.Kills)
			}
			fightRows := 0
			for _, rows := range [][]raidPlayerView{page.Ranked, page.Provisional, page.Unscored} {
				for _, row := range rows {
					fightRows += len(row.Fights)
				}
			}
			t.Logf("reported=%d acting=%d roster=%d affiliation=1-MINE/4-PARTY/5-RAID refused=%d player-fight-score-rows=%d", reported, len(acting), page.Players, skipped, fightRows)
			// In an unlisted instance the ten independently acting group members
			// establish a raid. Failed admission suppresses every score/evidence row.
			if page.Dungeon || fightRows != 10 {
				t.Fatalf("ten acting group members must be admitted as raid despite reported size %d: player-fight-score-rows=%d, want 10", reported, fightRows)
			}
		})
	}
}
