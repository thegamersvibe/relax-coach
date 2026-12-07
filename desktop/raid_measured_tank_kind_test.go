package main

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

var (
	shareTank = model.Actor{ID: "Player-9999-0AB00031", Name: "Sharetank-Example", Flags: 0x511}
	sharePeer = model.Actor{ID: "Player-9999-0AB00032", Name: "Sharepeer-Example", Flags: 0x512}
)

// Two boss kills, no talent lines (every spec unknown). Boss one: Sharetank
// (a warrior by its cast) takes five 100-damage swings, Sharepeer ONE
// 300-damage swing: 37.5% of the boss melee damage, 1 of 6 swings. Boss two:
// the boss's only swings hit Sharetank for 0 damage. peerSpell is Sharepeer's
// class cast from class-spells.json (0: no class evidence). kind picks the
// listed dungeon (329, group 5), an unlisted instance with a 5-player group
// (unknown kind) or with a raid-sized group (raid).
func raidMeasuredKindLog(t *testing.T, kind model.RunKind, peerSpell int64) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 2, 5, 20, 0, 0, 0, time.UTC)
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
	cast := func(delta time.Duration, src model.Actor, spell int64) {
		fields := append(fixture.Actor(src), fixture.Actor(model.Actor{})...)
		write(delta, "SPELL_CAST_SUCCESS", append(fields, fixture.Number(spell), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	instance, group := int64(556), int64(10)
	switch kind {
	case model.RunDungeon:
		instance, group = 329, 5
	case model.RunUnknown:
		group = 5
	}
	bossOne := model.Actor{ID: "Creature-0-1-556-1-424261-00000001", Name: "Synthetic Share Warden", Flags: 0xa48}
	bossTwo := model.Actor{ID: "Creature-0-1-556-1-424262-00000002", Name: "Synthetic Absorbed Warden", Flags: 0xa48}
	write(0, "ZONE_CHANGE", fixture.Number(instance), fixture.Text("Synthetic Share Hall"), fixture.Number(1))
	write(time.Second, "ENCOUNTER_START", fixture.Number(424261), fixture.Text(bossOne.Name), fixture.Number(1), fixture.Number(group), fixture.Number(instance))
	cast(1500*time.Millisecond, shareTank, 20569)
	if peerSpell != 0 {
		cast(1600*time.Millisecond, sharePeer, peerSpell)
	}
	swing(2*time.Second, shareTank, bossOne, 300)
	swing(3*time.Second, sharePeer, bossOne, 200)
	for i := time.Duration(0); i < 5; i++ {
		swing(4*time.Second+i*time.Millisecond, bossOne, shareTank, 100)
	}
	swing(5*time.Second, bossOne, sharePeer, 300)
	write(61*time.Second, "ENCOUNTER_END", fixture.Number(424261), fixture.Text(bossOne.Name), fixture.Number(1), fixture.Number(group), fixture.Number(1), fixture.Number(60000))
	write(200*time.Second, "ENCOUNTER_START", fixture.Number(424262), fixture.Text(bossTwo.Name), fixture.Number(1), fixture.Number(group), fixture.Number(instance))
	swing(201*time.Second, shareTank, bossTwo, 300)
	swing(202*time.Second, sharePeer, bossTwo, 200)
	swing(203*time.Second, bossTwo, shareTank, 0)
	swing(204*time.Second, bossTwo, shareTank, 0)
	write(260*time.Second, "ENCOUNTER_END", fixture.Number(424262), fixture.Text(bossTwo.Name), fixture.Number(1), fixture.Number(group), fixture.Number(1), fixture.Number(60000))
	write(400*time.Second, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
	return raw.Bytes()
}

// Boss roles by encounter id from a night file, per player name.
func raidMeasuredKindNightRoles(t *testing.T, night []byte) [2]map[string]string {
	t.Helper()
	var doc struct {
		Fights []struct {
			ID string `json:"id"`
		} `json:"fights"`
		Players map[string]struct {
			Fights map[string]struct {
				Role string `json:"role"`
			} `json:"fights"`
		} `json:"players"`
	}
	if err := json.Unmarshal(night, &doc); err != nil || len(doc.Fights) != 2 {
		t.Fatalf("night: %v, %d fights", err, len(doc.Fights))
	}
	var out [2]map[string]string
	for i, f := range doc.Fights {
		out[i] = map[string]string{}
		for name, p := range doc.Players {
			out[i][name] = p.Fights[f.ID].Role
		}
	}
	return out
}

// Roles straight from the fights layer with the app's production parameters,
// through Build and the two-pass Stream (the page and the worker read).
func raidMeasuredKindFightRoles(t *testing.T, raw []byte, kind model.RunKind) map[string][2]map[string]string {
	t.Helper()
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	params := raidFightParams(c)
	params.DetailsFor = func(model.Fight) bool { return true }
	var parsed logfmt.ParseReport
	var events []model.Event
	for e := range logfmt.Decode(bytes.NewReader(raw), &parsed) {
		events = append(events, e)
	}
	names := map[string]string{shareTank.ID: shareTank.Name, sharePeer.ID: sharePeer.Name}
	collect := func(fs []model.Fight) [2]map[string]string {
		var out [2]map[string]string
		for i := range out {
			out[i] = map[string]string{}
			for id, role := range fs[i].Roles {
				out[i][names[id]] = role
			}
		}
		return out
	}
	built, err := fights.Build(events, params)
	if err != nil || len(built.Runs) != 1 || built.Runs[0].Kind != kind || len(built.Runs[0].Fights) != 2 {
		t.Fatalf("build: %v, %d runs", err, len(built.Runs))
	}
	out := map[string][2]map[string]string{"fights.Build": collect(built.Runs[0].Fights)}
	var streamed []model.Fight
	decode := func(r io.Reader, emit func(model.Event)) error {
		var report logfmt.ParseReport
		for e := range logfmt.Decode(r, &report) {
			emit(e)
		}
		return report.ReadError
	}
	if _, err := fights.Stream(bytes.NewReader(raw), decode, params, func(sf fights.StreamedFight) error {
		f := sf.Fight
		f.Roles = map[string]string{}
		for id, role := range sf.Fight.Roles {
			f.Roles[id] = role
		}
		streamed = append(streamed, f)
		return nil
	}); err != nil || len(streamed) != 2 {
		t.Fatalf("stream: %v, %d fights", err, len(streamed))
	}
	out["fights.Stream"] = collect(streamed)
	return out
}

// Desktop page and fights paths with the production config: the melee-damage
// share tank rule is raid-only. A dungeon or unknown-kind run keeps the
// landed-swing roles (one big hit does not make a second tank; a boss whose
// swings did 0 damage keeps its tank); a raid keeps the share rule.
func TestRaidPageMeasuredTankRuleRaidOnly(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		kind     model.RunKind
		pageKind string // "" when the page path builds no night for this kind
		want     [2][2]string
	}{
		{"dungeon", model.RunDungeon, "dungeon", [2][2]string{{"tank", "dps"}, {"tank", "dps"}}},
		{"unknown kind", model.RunUnknown, "", [2][2]string{{"tank", "dps"}, {"tank", "dps"}}},
		{"raid", model.RunRaid, "raid", [2][2]string{{"tank", "tank"}, {"dps", "dps"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := raidMeasuredKindLog(t, tc.kind, 20569) // Sharepeer is a warrior too
			got := raidMeasuredKindFightRoles(t, raw, tc.kind)
			if tc.pageKind != "" {
				pages, err := readRaidPagesSelected(bytes.NewReader(raw), nil, c, "", -1, true)
				if err != nil || len(pages) != 1 {
					t.Fatalf("stream read: %v, %d pages", err, len(pages))
				}
				var head struct {
					Kind string `json:"kind"`
				}
				if err := json.Unmarshal(pages[0].NightFile.Bytes, &head); err != nil || head.Kind != tc.pageKind {
					t.Fatalf("night kind %q (%v), want %q", head.Kind, err, tc.pageKind)
				}
				got["page"] = raidMeasuredKindNightRoles(t, pages[0].NightFile.Bytes)
			}
			for path, roles := range got {
				for i, want := range tc.want {
					if roles[i][shareTank.Name] != want[0] || roles[i][sharePeer.Name] != want[1] {
						t.Errorf("%s: boss %d roles %v, want %s=%q %s=%q", path, i+1, roles[i], shareTank.Name, want[0], sharePeer.Name, want[1])
					}
				}
			}
		})
	}
}

// Raid, no talent data: the >= 20% boss melee share makes a tank only for a
// class that can tank (class-spells.json casts; the class list is specs.json
// data). A hunter stays dps; a warrior, druid, paladin or shaman is tank; a
// player with no class evidence stays dps (the conservative reading).
func TestRaidPageUnknownSpecShareTankNeedsTankClass(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		spell int64
		want  string
	}{
		{"hunter", 75, "dps"}, {"warrior", 20569, "tank"}, {"druid", 9841, "tank"},
		{"paladin", 19943, "tank"}, {"shaman", 17364, "tank"}, {"rogue", 16511, "dps"}, {"unknown class", 0, "dps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := raidMeasuredKindLog(t, model.RunRaid, tc.spell)
			got := raidMeasuredKindFightRoles(t, raw, model.RunRaid)
			pages, err := readRaidPagesSelected(bytes.NewReader(raw), nil, c, "", -1, true)
			if err != nil || len(pages) != 1 {
				t.Fatalf("stream read: %v, %d pages", err, len(pages))
			}
			got["page"] = raidMeasuredKindNightRoles(t, pages[0].NightFile.Bytes)
			for path, roles := range got {
				if roles[0][shareTank.Name] != "tank" || roles[0][sharePeer.Name] != tc.want {
					t.Errorf("%s: boss roles %v, want %s tank beside %s=%q", path, roles[0], shareTank.Name, sharePeer.Name, tc.want)
				}
			}
		})
	}
}
