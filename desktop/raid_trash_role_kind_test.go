package main

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

var (
	kindTank = model.Actor{ID: "Player-9999-0AB00021", Name: "Kindtank-Example", Flags: 0x511}
	kindPeer = model.Actor{ID: "Player-9999-0AB00022", Name: "Kindpeer-Example", Flags: 0x512}
)

// One boss kill then one trash pull. Kindtank takes every boss swing and only
// deals damage on trash; Kindpeer deals damage on the boss and takes every
// trash swing. dungeon uses the listed dungeon (329, group 5); otherwise an
// unlisted instance with a raid-sized group, which segments as a raid.
func raidTrashKindLog(t *testing.T, dungeon bool) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 2, 4, 20, 0, 0, 0, time.UTC)
	write := func(delta time.Duration, event string, fields ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&raw, at.Add(delta), 4, event, fields...); err != nil {
			t.Fatal(err)
		}
	}
	swing := func(delta time.Duration, src, dst model.Actor, amount int64) {
		fields := append(append(fixture.Actor(src), fixture.Actor(dst)...), fixture.Advanced(model.Event{InfoUnit: src.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		for _, v := range []int64{amount, amount, -1, 1, 0, 0, 0, 0, 0, 0} {
			fields = append(fields, fixture.Number(v))
		}
		write(delta, "SWING_DAMAGE_LANDED", fields...)
	}
	instance, group := int64(555), int64(10)
	if dungeon {
		instance, group = 329, 5
	}
	boss := model.Actor{ID: "Creature-0-1-555-1-424251-00000001", Name: "Synthetic Kind Warden", Flags: 0xa48}
	npc := model.Actor{ID: "Creature-0-1-555-1-424252-00000002", Name: "Synthetic Kind Brute", Flags: 0xa48}
	write(0, "ZONE_CHANGE", fixture.Number(instance), fixture.Text("Synthetic Kind Hall"), fixture.Number(1))
	write(time.Second, "ENCOUNTER_START", fixture.Number(424251), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(group), fixture.Number(instance))
	// Kindtank's class (a warrior cast): on raids an unknown spec needs a
	// tank-capable class before the melee share makes a tank.
	write(1500*time.Millisecond, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(kindTank), fixture.Actor(model.Actor{})...), fixture.Number(20569), fixture.Text("Invented Class Cast"), "0x1")...)
	swing(2*time.Second, kindTank, boss, 300)
	swing(3*time.Second, kindPeer, boss, 200)
	swing(4*time.Second, boss, kindTank, 400)
	write(61*time.Second, "ENCOUNTER_END", fixture.Number(424251), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(group), fixture.Number(1), fixture.Number(60000))
	swing(200*time.Second, kindTank, npc, 110)
	swing(200*time.Second+time.Millisecond, kindPeer, npc, 110)
	swing(201*time.Second, npc, kindPeer, 400)
	write(280*time.Second, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
	return raw.Bytes()
}

// Trash roles per player name read from a night file.
func raidTrashKindRoles(t *testing.T, night []byte) map[string]string {
	t.Helper()
	var doc struct {
		Fights []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		} `json:"fights"`
		Players map[string]struct {
			Fights map[string]struct {
				Role string `json:"role"`
			} `json:"fights"`
		} `json:"players"`
	}
	if err := json.Unmarshal(night, &doc); err != nil {
		t.Fatal(err)
	}
	trash := ""
	for _, f := range doc.Fights {
		if f.Type != "boss" {
			trash = f.ID
		}
	}
	if trash == "" || len(doc.Fights) != 2 {
		t.Fatalf("fights=%d trash=%q", len(doc.Fights), trash)
	}
	out := map[string]string{}
	for name, p := range doc.Players {
		out[name] = p.Fights[trash].Role
	}
	return out
}

// Desktop page path (two-pass Stream and the Build path): trash follows the
// night role in raid runs only; a dungeon keeps each trash fight's measured
// role. The kind comes from the fights layer's run label.
func TestRaidPageTrashNightRoleRaidOnly(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		dungeon  bool
		kind     model.RunKind
		tank     string
		peer     string
		pageKind string
	}{
		{"dungeon", true, model.RunDungeon, "dps", "tank", "dungeon"},
		{"raid", false, model.RunRaid, "tank", "dps", "raid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := raidTrashKindLog(t, tc.dungeon)
			pages, err := readRaidPagesSelected(bytes.NewReader(raw), nil, c, "", -1, true)
			if err != nil || len(pages) != 1 {
				t.Fatalf("stream read: %v, %d pages", err, len(pages))
			}
			nights := map[string][]byte{"Stream": pages[0].NightFile.Bytes}
			var parsed logfmt.ParseReport
			var events []model.Event
			for e := range logfmt.Decode(bytes.NewReader(raw), &parsed) {
				events = append(events, e)
			}
			params := raidFightParams(c)
			params.DetailsFor = func(model.Fight) bool { return true }
			built, err := fights.Build(events, params)
			if err != nil || len(built.Runs) != 1 || built.Runs[0].Kind != tc.kind {
				t.Fatalf("build: %v, %d runs", err, len(built.Runs))
			}
			page, err := buildRaidPage(built.Runs[0], parsed, nil, c)
			if err != nil {
				t.Fatal(err)
			}
			nights["Build"] = page.NightFile.Bytes
			for mode, night := range nights {
				var head struct {
					Kind string `json:"kind"`
				}
				if err := json.Unmarshal(night, &head); err != nil || head.Kind != tc.pageKind {
					t.Fatalf("%s: night kind %q (%v), want %q", mode, head.Kind, err, tc.pageKind)
				}
				roles := raidTrashKindRoles(t, night)
				if roles[kindTank.Name] != tc.tank || roles[kindPeer.Name] != tc.peer {
					t.Errorf("%s: trash roles %v, want %s=%q %s=%q", mode, roles, kindTank.Name, tc.tank, kindPeer.Name, tc.peer)
				}
			}
		})
	}
}
