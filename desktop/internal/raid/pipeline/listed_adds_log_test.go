package pipeline

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

type addHit struct {
	src    model.Actor
	npc    int64
	amount int64
	inside string // the player the log names as the unit's owner
}

const listedPull = 60000

var (
	listedDpsB = model.Actor{ID: "Player-999-FA0C0006", Name: "SampleZ-TestRealm", Flags: 0x512}
	listedDpsC = model.Actor{ID: "Player-999-FA0C0007", Name: "SampleW-TestRealm", Flags: 0x512}
	listedPet  = model.Actor{ID: "Pet-0-0-0-0-416-0000000A", Name: "Invented Companion", Flags: 0x1112}
)

// listedLog is one raid kill of the encounter. The boss swings at the tank all
// pull; each of the three damage dealers hits it for 1,000. Then come the
// hits, and an add that swings at the first damage dealer.
func listedLog(t *testing.T, encounter, boss int64, hits []addHit) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 9, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	unit := func(npc int64) model.Actor {
		return model.Actor{ID: fmt.Sprintf("Creature-0-0-0-0-%d-000000%02d", npc, npc%90+10), Name: fmt.Sprintf("Invented Unit %d", npc), Flags: 0xa48}
	}
	hit := func(ms int64, src, dst, info model.Actor, owner string, max, amount int64, spell bool) {
		event, f := "SWING_DAMAGE_LANDED", append(fixture.Actor(src), fixture.Actor(dst)...)
		if spell {
			event = "SPELL_DAMAGE"
			f = append(f, fixture.Number(900401), fixture.Text("Invented Shot"), "0x1")
		}
		f = append(f, fixture.Advanced(model.Event{InfoUnit: info.ID, InfoOwnerID: owner, HP: model.Some(max * 9 / 10), HPMax: model.Some(max)})...)
		for _, n := range []int64{amount, amount, -1, 1, 0, 0, 0, 0, 0, 0} {
			f = append(f, fixture.Number(n))
		}
		if spell {
			f = append(f, "ST")
		}
		line(ms, event, f...)
	}
	cast := func(ms int64, a model.Actor, id int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(a), fixture.Actor(model.Actor{})...), fixture.Number(id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "2981", fixture.Text("Synthetic Summit"), "242")
	enc := fixture.Number(encounter)
	line(1000, "ENCOUNTER_START", enc, fixture.Text("Invented Encounter"), "242", "20", "2981")
	cast(1500, multiTankA, 20569)
	bossUnit, dealers := unit(boss), []model.Actor{multiDps, listedDpsB, listedDpsC}
	for i, a := range dealers {
		cast(1500, a, 75)
		hit(2000+int64(i), a, bossUnit, bossUnit, "", 900000, 1000, true)
	}
	for ms := int64(3000); ms < 23000; ms += 1000 {
		hit(ms, bossUnit, multiTankA, bossUnit, "", 900000, 100, false)
	}
	for i, h := range hits {
		dst := unit(h.npc)
		hit(24000+int64(i)*100, h.src, dst, dst, h.inside, 5000, h.amount, true)
	}
	if len(hits) > 0 {
		for ms := int64(30000); ms < 40000; ms += 1000 {
			hit(ms, unit(hits[0].npc), multiDps, unit(hits[0].npc), hits[0].inside, 5000, 100, false)
		}
	}
	line(45000, "UNIT_DIED", append(append(fixture.Actor(model.Actor{}), fixture.Actor(listedDpsC)...), "0")...)
	hit(50000, listedPet, bossUnit, listedPet, listedDpsC.ID, 3000, 1, false) // names the pet's owner
	line(1000+listedPull, "ENCOUNTER_END", enc, fixture.Text("Invented Encounter"), "242", "20", "1", fixture.Number(listedPull))
	line(500000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

func listedNight(t *testing.T, raw []byte, c cfg.Config) (map[string]map[string]int64, map[string]any) {
	t.Helper()
	nights, err := Build(bytes.NewReader(raw), nil, c, Options{Engine: "test", PackFormats: []int{}})
	if err != nil || len(nights) != 1 || nights[0].Status != StatusPublished {
		t.Fatalf("nights %d, %v", len(nights), err)
	}
	var night multiUnitNight
	var all map[string]any
	if err := json.Unmarshal(nights[0].File.Bytes, &night); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(nights[0].File.Bytes, &all); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]int64{}
	for name, p := range night.Players {
		for _, f := range p.Fights {
			if o := f.Parts["output"]; o != nil {
				out[name] = o.Evidence.Counts
			}
		}
	}
	return out, all
}

// The shipped lists, through the real log parser: listed adds count, also a
// bubble, tomb or bramble whose owner is the player inside, and a pet's hits
// count for its owner. Every other unit counts nothing.
func TestShippedAddLists(t *testing.T) {
	const talon, sentinel, bear = 270764, 270731, 256700
	for _, tc := range []struct {
		name            string
		encounter, boss int64
		hit             addHit
		want            int64
	}{
		{"3342 Druid of the Talon", 3342, 250200, addHit{listedDpsB, talon, 5000, ""}, 5000},
		{"3342 Blackthorne Sentinel", 3342, 250200, addHit{listedDpsB, sentinel, 5000, ""}, 5000},
		{"3342 the bear", 3342, 250200, addHit{listedDpsB, bear, 5000, ""}, 0},
		{"3486 Earth Totem", 3486, 250300, addHit{listedDpsB, 267484, 5000, ""}, 5000},
		{"3486 Raging Rumbler", 3486, 250300, addHit{listedDpsB, 267629, 5000, ""}, 0},
		{"3486 bubble", 3486, 250300, addHit{listedDpsB, 268428, 5000, multiDps.ID}, 5000},
		{"3349 tomb", 3349, 250400, addHit{listedDpsB, 256746, 5000, multiDps.ID}, 5000},
		{"3348 bramble", 3348, 250500, addHit{listedDpsB, 257210, 5000, multiDps.ID}, 5000},
		{"3486 a player's own unit", 3486, 250300, addHit{listedDpsB, 416001, 5000, multiDps.ID}, 0},
		{"3337 Treant", 3337, 250600, addHit{listedDpsB, 249823, 5000, ""}, 5000},
		{"3338 Horror", 3338, 250700, addHit{listedDpsB, 257495, 5000, ""}, 5000},
		{"3483 Tear", 3483, 250800, addHit{listedDpsB, 264891, 5000, ""}, 5000},
		{"3490 Avatar", 3490, 250900, addHit{listedDpsB, 261108, 5000, ""}, 5000},
		{"a pet", 3486, 250300, addHit{listedPet, 267484, 5000, ""}, 5000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := listedLog(t, tc.encounter, tc.boss, []addHit{tc.hit})
			c := testConfig(t)
			e, _ := c.Encounter(tc.encounter)
			if len(e.BossUnits) > 0 {
				raw = listedLog(t, tc.encounter, e.BossUnits[0].ID, []addHit{tc.hit})
			}
			counts, _ := listedNight(t, raw, c)
			who := listedDpsB
			if tc.hit.src.ID == listedPet.ID {
				who = listedDpsC
			}
			n, ok := counts[who.Name]["add_damage"]
			if !ok || n != tc.want || counts[who.Name]["add_weight_den"] != 2 {
				t.Errorf("%s: %v, want add_damage %d", who.Name, counts[who.Name], tc.want)
			}
			if n := counts[multiDps.Name]["add_damage"]; n != 0 {
				t.Errorf("the player inside got %d", n)
			}
		})
	}
}

// A list touches Output only: the same boss unit, roles, deaths, Activity and
// Mechanics as without it.
func TestAddListsTouchOnlyOutput(t *testing.T) {
	for _, tc := range []struct{ encounter, add int64 }{{3348, 257210}, {3483, 264891}, {3486, 267484}, {3347, 275929}} {
		c := testConfig(t)
		without := c.Snapshot() // detached: the lookups of a loaded config never see an edit
		for i := range without.Encounters.Encounters {
			without.Encounters.Encounters[i].TargetRule = nil
		}
		if tc.encounter != 3347 { // its entry also names the bosses
			without.Encounters.Encounters = slices.DeleteFunc(without.Encounters.Encounters, func(e cfg.EncounterRule) bool { return e.ID == tc.encounter })
		}
		boss := int64(250300)
		if tc.encounter == 3347 {
			boss = 250082
		}
		raw := listedLog(t, tc.encounter, boss, []addHit{{listedDpsB, tc.add, 5000, ""}})
		out, a := listedNight(t, raw, c)
		plain, b := listedNight(t, raw, without)
		if out[listedDpsB.Name]["add_damage"] != 5000 || out[listedDpsB.Name]["boss_damage"] != 1000 || plain[listedDpsB.Name]["boss_damage"] != 1000 {
			t.Errorf("%d: %v and %v", tc.encounter, out[listedDpsB.Name], plain[listedDpsB.Name])
		}
		for name, counts := range plain {
			if n, ok := counts["add_damage"]; ok {
				t.Errorf("%d: %s has add_damage %d without a list", tc.encounter, name, n)
			}
		}
		for _, night := range []map[string]any{a, b} {
			for _, p := range night["players"].(map[string]any) {
				for _, f := range p.(map[string]any)["fights"].(map[string]any) {
					delete(f.(map[string]any)["parts"].(map[string]any), "output")
				}
			}
		}
		for name, p := range a["players"].(map[string]any) {
			mine, other := p.(map[string]any)["deaths"].([]any), b["players"].(map[string]any)[name].(map[string]any)["deaths"].([]any)
			if want := name == listedDpsC.Name; len(mine) == 1 != want || !reflect.DeepEqual(mine, other) {
				t.Errorf("%d %s deaths %v, without a list %v", tc.encounter, name, mine, other)
			}
			for id, f := range p.(map[string]any)["fights"].(map[string]any) {
				g := b["players"].(map[string]any)[name].(map[string]any)["fights"].(map[string]any)[id].(map[string]any)
				for _, k := range []string{"role", "flags", "parts"} {
					if !reflect.DeepEqual(f.(map[string]any)[k], g[k]) {
						t.Errorf("%d %s %s: %v, without a list %v", tc.encounter, name, k, f.(map[string]any)[k], g[k])
					}
				}
			}
		}
		if a["fights"] == nil || !reflect.DeepEqual(a["fights"], b["fights"]) {
			t.Errorf("%d: fights differ:\n%v\n%v", tc.encounter, a["fights"], b["fights"])
		}
	}
}
