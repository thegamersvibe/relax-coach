package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Pull-snapshot ids from the shipped rules: a catalogue flask (Flask of the
// Titans) and Well Fed aura, an unticked raid-buff row, an unticked elixir row,
// and an id in neither list nor catalogue.
const (
	pullFlask   = 17626
	pullWellFed = 1248422
	pullRaid    = 21564
	pullElixir  = 11334
	pullOutside = 7
)

// pullBuffsNightLog is one boss kill by six synthetic players whose pull
// snapshots list the five ids above and whose fight has no aura event.
func pullBuffsNightLog(t *testing.T) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 3, 4, 20, 0, 0, 0, time.UTC)
	write := func(delta time.Duration, event string, fields ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&raw, at.Add(delta), 4, event, fields...); err != nil {
			t.Fatal(err)
		}
	}
	boss := model.Actor{ID: "Creature-0-1-99-1-42-00000001", Name: "Training Colossus", Flags: 0xa48}
	players := make([]model.Actor, 6)
	for i := range players {
		players[i] = model.Actor{ID: "Player-8888-0000BD0" + string(rune('1'+i)), Name: "Pullcheck" + string(rune('A'+i)) + "-Example", Flags: 0x514}
	}
	write(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	write(time.Millisecond, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Synthetic Instance"), fixture.Number(1))
	write(time.Second, "ENCOUNTER_START", fixture.Number(3062), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(10), fixture.Number(99))
	for _, p := range players {
		info := model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)}
		for _, id := range []int64{pullFlask, pullWellFed, pullRaid, pullElixir, pullOutside} {
			info.Auras = append(info.Auras, model.Aura{CasterID: p.ID, SpellID: id, Stacks: 1})
		}
		write(time.Second+time.Millisecond, "COMBATANT_INFO", fixture.Combatant(info)...)
	}
	for i, p := range players {
		hit := append(fixture.Actor(p), fixture.Actor(boss)...)
		hit = append(hit, fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		for _, v := range []int64{6000, 6000, -1, 1, 0, 0, 0, 0, 0, 0} {
			hit = append(hit, fixture.Number(v))
		}
		write(time.Duration(i+2)*time.Second, "SWING_DAMAGE_LANDED", hit...)
	}
	write(61*time.Second, "ENCOUNTER_END", fixture.Number(3062), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(10), fixture.Number(1), fixture.Number(60000))
	write(70*time.Second, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
	return raw.Bytes()
}

// pullPackParts splits a pack's parts into the auras extra objects and the
// gzip bytes of every other part, in order.
func pullPackParts(t *testing.T, p raidPageModel) (auras []map[string]any, others [][]byte) {
	t.Helper()
	for _, pack := range p.BrowsePacks {
		for _, part := range pack.Parts {
			z, err := gzip.NewReader(bytes.NewReader(part.Gzip))
			if err != nil {
				t.Fatal(err)
			}
			raw, err := io.ReadAll(z)
			if err != nil {
				t.Fatal(err)
			}
			var v map[string]any
			if err := json.Unmarshal(raw, &v); err != nil {
				t.Fatal(err)
			}
			if v["kind"] == "auras" {
				auras = append(auras, v)
			} else {
				others = append(others, part.Gzip)
			}
		}
	}
	return auras, others
}

// The pull buffs are display only. Through the app's own page path with the
// shipped rules, the same nights give byte-identical night files, identical
// page models (every score, coverage and evidence count) and identical base
// pack parts whether or not the auras lane is registered; and the registered
// lane writes the pull-snapshot flask, Well Fed, raid buff and elixir rows
// (open at start, no aura event in the fight) but none for an id outside the
// set. Fixtures: this night and the existing enchants night.
func TestRaidPullBuffsLeaveNightFileAndScoresUnchanged(t *testing.T) {
	requireReleaseExtrasAtStart(t)
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	enchants, _ := enchantsNightLog(t)
	for name, raw := range map[string][]byte{"pull buffs": pullBuffsNightLog(t), "enchants": enchants} {
		t.Run(name, func(t *testing.T) {
			read := func() raidPageModel {
				t.Helper()
				pages, err := readRaidPagesSelected(bytes.NewReader(raw), nil, c, "", -1, true)
				if err != nil || len(pages) != 1 || len(pages[0].BrowsePacks) != 2 {
					t.Fatalf("pages=%d err=%v", len(pages), err)
				}
				return pages[0]
			}
			with := read()
			t.Cleanup(resetRaidBrowseExtras)
			raidBrowseExtras = browse.Registry{}
			for _, x := range []browse.Extra{browse.GearExtra{Enchants: raidEnchantRules}, browse.Positions{}} {
				if err := raidBrowseExtras.Register(x); err != nil {
					t.Fatal(err)
				}
			}
			without := read()
			resetRaidBrowseExtras()
			if !bytes.Equal(with.NightFile.Bytes, without.NightFile.Bytes) {
				t.Fatal("the night file moved with the auras lane")
			}
			aurasWith, othersWith := pullPackParts(t, with)
			aurasWithout, othersWithout := pullPackParts(t, without)
			if len(aurasWith) == 0 || len(aurasWithout) != 0 || !reflect.DeepEqual(othersWith, othersWithout) {
				t.Fatalf("auras objects %d and %d; base and other parts equal=%v", len(aurasWith), len(aurasWithout), reflect.DeepEqual(othersWith, othersWithout))
			}
			with.BrowsePacks, without.BrowsePacks = nil, nil
			if !reflect.DeepEqual(with, without) {
				t.Fatal("the page model (scores, coverage, evidence) moved with the auras lane")
			}
			if name != "pull buffs" {
				return
			}
			rows := map[float64]int{}
			for _, v := range aurasWith {
				spells := v["spells"].([]any)
				for _, p := range v["players"].([]any) {
					for _, a := range p.(map[string]any)["auras"].([]any) {
						row := a.(map[string]any)
						s := spells[int(row["spell"].(float64))].([]any)
						if row["openAtStart"] == true && row["applications"] == float64(0) && s[2] == "BUFF" {
							rows[s[0].(float64)]++
						}
					}
				}
			}
			for _, id := range []float64{pullFlask, pullWellFed, pullRaid, pullElixir} {
				if rows[id] != 6 {
					t.Errorf("pull buff %d: %d open-at-start rows, want one per player (6)", int64(id), rows[id])
				}
			}
			if rows[pullOutside] != 0 {
				t.Errorf("id outside the set wrote %d rows", rows[pullOutside])
			}
		})
	}
}
