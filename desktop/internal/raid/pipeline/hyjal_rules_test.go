package pipeline

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Spell and unit ids of the Hyjal Summit rules (rules/raid/encounters-enabled.json).
const (
	hyjalWildSlash    = 1250494 // Bandalar 3337, avoidable for dps and healers
	hyjalBoilingWater = 1328846 // Gharalis 3345, avoidable for every role; the player is its own source
	hyjalGharalisNPC  = 250075  // a Vehicle- unit
	hyjalKathrisNPC   = 254472  // a Creature- unit with more max health
)

var (
	hyjalTank  = model.Actor{ID: "Player-999-FA0B0001", Name: "SampleT-TestRealm", Flags: 0x511}
	hyjalSlash = model.Actor{ID: "Player-999-FA0B0002", Name: "SampleS-TestRealm", Flags: 0x512}
	hyjalDps   = model.Actor{ID: "Player-999-FA0B0003", Name: "SampleD-TestRealm", Flags: 0x512}
	hyjalWater = model.Actor{ID: "Player-999-FA0B0004", Name: "SampleW-TestRealm", Flags: 0x512}
)

// hyjalLog is an invented Hyjal Summit night (instance 2981) with two kills.
// Bandalar 3337: a warrior tank takes every boss swing; Wild Slash kills a
// hunter, then the tank. Gharalis 3345: the boss is a Vehicle- unit (npc
// 250075, 1M max health) beside Kathris, a Creature- unit (npc 254472, 2M), so
// the max-health rule alone picks Kathris. SampleD deals 10 x 500 to the
// Vehicle and 10 x 100 to Kathris; SampleW dies to his own Boiling Water.
func hyjalLog(t *testing.T) []byte {
	t.Helper()
	// Lines are collected, then written in time order: one backward clock step
	// would make the death review decline every rule in the fight.
	type row struct {
		ms     int64
		name   string
		fields []fixture.Field
	}
	var rows []row
	line := func(ms int64, name string, f ...fixture.Field) { rows = append(rows, row{ms, name, f}) }
	adv := func(unit model.Actor, hp, max int64) []fixture.Field {
		return fixture.Advanced(model.Event{InfoUnit: unit.ID, HP: model.Some(hp), HPMax: model.Some(max)})
	}
	nums := func(v ...int64) []fixture.Field {
		out := make([]fixture.Field, len(v))
		for i, n := range v {
			out[i] = fixture.Number(n)
		}
		return out
	}
	pair := func(src, dst model.Actor) []fixture.Field { return append(fixture.Actor(src), fixture.Actor(dst)...) }
	spell := func(ms int64, event string, src, dst model.Actor, id int64, name string, info model.Actor, max, amount, overkill int64) {
		f := append(append(pair(src, dst), fixture.Number(id), fixture.Text(name), "0x1"), adv(info, max/2, max)...)
		line(ms, event, append(append(f, nums(amount, amount, overkill, 1, 0, 0, 0, 0, 0, 0)...), "ST")...)
	}
	swing := func(ms int64, src, dst model.Actor, amount int64) {
		f := append(pair(src, dst), adv(src, 900000, 1000000)...)
		line(ms, "SWING_DAMAGE_LANDED", append(f, nums(amount, amount, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
	}
	cast := func(ms int64, src model.Actor, id int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(src), fixture.Actor(model.Actor{})...), fixture.Number(id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	died := func(ms int64, p model.Actor) {
		line(ms, "UNIT_DIED", append(pair(model.Actor{}, p), "0")...)
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "2981", fixture.Text("Synthetic Summit"), "242")

	guardian := model.Actor{ID: "Creature-0-0-0-0-700031-00000001", Name: "Practice Summit Guardian", Flags: 0xa48}
	line(1000, "ENCOUNTER_START", "3337", fixture.Text("Practice Summit Guardian"), "242", "20", "2981")
	cast(1500, hyjalTank, 20569)
	for _, p := range []model.Actor{hyjalSlash, hyjalDps, hyjalWater} {
		cast(1600, p, 75)
	}
	for ms := int64(2000); ms <= 38000; ms += 2000 {
		swing(ms, guardian, hyjalTank, 100)
		swing(ms+10, hyjalTank, guardian, 50)
		for _, p := range []model.Actor{hyjalSlash, hyjalDps, hyjalWater} {
			if p == hyjalSlash && ms > 20000 {
				continue
			}
			spell(ms+20, "SPELL_DAMAGE", p, guardian, 900401, "Invented Shot", guardian, 1000000, 200, -1)
		}
	}
	spell(20500, "SPELL_DAMAGE", guardian, hyjalSlash, hyjalWildSlash, "Wild Slash", hyjalSlash, 10000, 12000, 2000)
	died(20510, hyjalSlash)
	spell(39000, "SPELL_DAMAGE", guardian, hyjalTank, hyjalWildSlash, "Wild Slash", hyjalTank, 10000, 12000, 2000)
	died(39010, hyjalTank)
	for ms := int64(40000); ms <= 58000; ms += 2000 {
		spell(ms, "SPELL_DAMAGE", hyjalDps, guardian, 900401, "Invented Shot", guardian, 1000000, 200, -1)
	}
	line(61000, "ENCOUNTER_END", "3337", fixture.Text("Practice Summit Guardian"), "242", "20", "1", "60000")

	vehicle := model.Actor{ID: "Vehicle-0-0-0-0-250075-00000002", Name: "Gharalis the Abyssal", Flags: 0xa48}
	kathris := model.Actor{ID: "Creature-0-0-0-0-254472-00000003", Name: "Kathris", Flags: 0xa48}
	line(200000, "ENCOUNTER_START", "3345", fixture.Text("Gharalis the Abyssal"), "242", "20", "2981")
	for ms := int64(201000); ms <= 258000; ms += 3000 {
		cast(ms, hyjalDps, 75)
		cast(ms+1, hyjalWater, 75)
	}
	for i := int64(0); i < 10; i++ {
		ms := 202000 + i*5000
		spell(ms, "SPELL_DAMAGE", hyjalDps, vehicle, 900401, "Invented Shot", vehicle, 1000000, 500, -1)
		spell(ms+100, "SPELL_DAMAGE", hyjalDps, kathris, 900401, "Invented Shot", kathris, 2000000, 100, -1)
	}
	spell(230000, "SPELL_PERIODIC_DAMAGE", hyjalWater, hyjalWater, hyjalBoilingWater, "Boiling Water", hyjalWater, 10000, 12000, 2000)
	died(230010, hyjalWater)
	line(260000, "ENCOUNTER_END", "3345", fixture.Text("Gharalis the Abyssal"), "242", "20", "1", "60000")
	line(400000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	slices.SortStableFunc(rows, func(a, b row) int { return cmp.Compare(a.ms, b.ms) })
	var b bytes.Buffer
	at := time.Date(2026, 1, 9, 19, 0, 0, 0, time.UTC)
	for _, r := range rows {
		if err := fixture.Write(&b, at.Add(time.Duration(r.ms)*time.Millisecond), 0, r.name, r.fields...); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

// R1: Gharalis 3345 lists both units, so the fight's boss units hold the
// Vehicle- boss and Kathris, and damage to the Vehicle counts as boss damage.
// R2: a death whose killing blow is Boiling Water is the player's own avoidable
// death; Wild Slash is avoidable for a dps and never for a tank.
func TestHyjalRulesBossUnitsAndAvoidableDeaths(t *testing.T) {
	c := testConfig(t)
	raw := hyjalLog(t)

	res, err := fights.Read(bytes.NewReader(raw), func(r io.Reader, emit func(model.Event)) error {
		var rep logfmt.ParseReport
		for e := range logfmt.Decode(r, &rep) {
			emit(e)
		}
		return rep.ReadError
	}, FightParams(c))
	if err != nil {
		t.Fatal(err)
	}
	var units []string
	found := 0
	for _, run := range res.Runs {
		for _, f := range run.Fights {
			if f.Boss && f.EncounterID == 3345 {
				found++
				units = f.BossUnits
			}
		}
	}
	want := []string{"Creature-0-0-0-0-254472-00000003", "Vehicle-0-0-0-0-250075-00000002"}
	if found != 1 || !slices.Equal(units, want) {
		t.Errorf("3345 fights=%d boss units=%v, want %v", found, units, want)
	}

	nights, err := Build(bytes.NewReader(raw), nil, c, Options{Engine: "test", PackFormats: []int{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(nights) != 1 || nights[0].Status != StatusPublished {
		t.Fatalf("nights=%d %+v", len(nights), nights)
	}
	type deathRow struct {
		FightID   string   `json:"fightId"`
		Cause     string   `json:"cause"`
		OwnerKind string   `json:"ownerKind"`
		Owners    []string `json:"owners"`
	}
	var night struct {
		Fights []struct {
			ID          string `json:"id"`
			EncounterID int64  `json:"encounterId"`
			Outcome     string `json:"outcome"`
		} `json:"fights"`
		Players map[string]struct {
			Deaths []deathRow `json:"deaths"`
			Fights map[string]struct {
				Role  string `json:"role"`
				Parts struct {
					Output *struct {
						Evidence struct {
							Counts map[string]int64 `json:"counts"`
						} `json:"evidence"`
					} `json:"output"`
				} `json:"parts"`
			} `json:"fights"`
		} `json:"players"`
	}
	if err := json.Unmarshal(nights[0].File.Bytes, &night); err != nil {
		t.Fatal(err)
	}
	ids := map[int64]string{}
	for _, f := range night.Fights {
		if f.Outcome == "kill" {
			ids[f.EncounterID] = f.ID
		}
	}
	bandalar, gharalis := ids[3337], ids[3345]
	if bandalar == "" || gharalis == "" {
		t.Fatalf("kills: %v", ids)
	}

	out := night.Players[hyjalDps.Name].Fights[gharalis].Parts.Output
	if out == nil || out.Evidence.Counts["boss_damage"] != 6000 {
		t.Errorf("3345 boss damage: %+v, want 6000 (5000 to the Vehicle + 1000 to Kathris)", out)
	}

	death := func(p model.Actor, fight string) deathRow {
		t.Helper()
		rows := night.Players[p.Name].Deaths
		if len(rows) != 1 || rows[0].FightID != fight {
			t.Fatalf("%s deaths: %+v, want one in %s", p.Name, rows, fight)
		}
		return rows[0]
	}
	owned := func(what string, p model.Actor, d deathRow) {
		t.Helper()
		if d.Cause != "avoidable" || d.OwnerKind != model.OwnerPlayer || !slices.Equal(d.Owners, []string{p.Name}) {
			t.Errorf("%s: %+v, want avoidable owned by %s", what, d, p.Name)
		}
	}
	owned("Boiling Water", hyjalWater, death(hyjalWater, gharalis))
	if role := night.Players[hyjalSlash.Name].Fights[bandalar].Role; role != "dps" {
		t.Fatalf("Wild Slash dps victim role=%q", role)
	}
	owned("Wild Slash on a dps", hyjalSlash, death(hyjalSlash, bandalar))
	if role := night.Players[hyjalTank.Name].Fights[bandalar].Role; role != "tank" {
		t.Fatalf("Wild Slash tank victim role=%q", role)
	}
	if d := death(hyjalTank, bandalar); d.Cause == "avoidable" || d.OwnerKind == model.OwnerPlayer {
		t.Errorf("Wild Slash on a tank: %+v, want not avoidable", d)
	}
}

// hyjalGharalisTanksLog is an invented Gharalis 3345 kill with two warrior
// tanks: the Vehicle's swings land only on SampleT, Kathris's only on SampleK,
// split vehicle:kathris (percent of all boss melee). SampleD shoots both units.
func hyjalGharalisTanksLog(t *testing.T, vehicle, kathris int64) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 9, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	nums := func(v ...int64) []fixture.Field {
		out := make([]fixture.Field, len(v))
		for i, n := range v {
			out[i] = fixture.Number(n)
		}
		return out
	}
	hit := func(ms int64, event string, src, dst, info model.Actor, max, amount int64, spell ...fixture.Field) {
		f := append(append(append(fixture.Actor(src), fixture.Actor(dst)...), spell...), fixture.Advanced(model.Event{InfoUnit: info.ID, HP: model.Some(max * 9 / 10), HPMax: model.Some(max)})...)
		f = append(f, nums(amount, amount, -1, 1, 0, 0, 0, 0, 0, 0)...)
		if len(spell) > 0 {
			f = append(f, "ST")
		}
		line(ms, event, f...)
	}
	kathrisTank := model.Actor{ID: "Player-999-FA0B0005", Name: "SampleK-TestRealm", Flags: 0x512}
	unitV := model.Actor{ID: "Vehicle-0-0-0-0-250075-00000002", Name: "Gharalis the Abyssal", Flags: 0xa48}
	unitK := model.Actor{ID: "Creature-0-0-0-0-254472-00000003", Name: "Kathris", Flags: 0xa48}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "2981", fixture.Text("Synthetic Summit"), "242")
	line(1000, "ENCOUNTER_START", "3345", fixture.Text("Gharalis the Abyssal"), "242", "20", "2981")
	for _, p := range []struct {
		a  model.Actor
		id int64
	}{{hyjalTank, 20569}, {kathrisTank, 20569}, {hyjalDps, 75}} {
		line(1500, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(p.a), fixture.Actor(model.Actor{})...), fixture.Number(p.id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	shot := []fixture.Field{fixture.Number(900401), fixture.Text("Invented Shot"), "0x1"}
	for ms := int64(2000); ms <= 56000; ms += 2000 {
		hit(ms, "SWING_DAMAGE_LANDED", unitV, hyjalTank, unitV, 1000000, vehicle*10)
		hit(ms+10, "SWING_DAMAGE_LANDED", unitK, kathrisTank, unitK, 2000000, kathris*10)
		hit(ms+20, "SWING_DAMAGE_LANDED", hyjalTank, unitV, hyjalTank, 10000, 50)
		hit(ms+30, "SWING_DAMAGE_LANDED", kathrisTank, unitK, kathrisTank, 10000, 50)
		hit(ms+40, "SPELL_DAMAGE", hyjalDps, unitV, unitV, 1000000, 300, shot...)
		hit(ms+50, "SPELL_DAMAGE", hyjalDps, unitK, unitK, 2000000, 100, shot...)
	}
	line(61000, "ENCOUNTER_END", "3345", fixture.Text("Gharalis the Abyssal"), "242", "20", "1", "60000")
	line(200000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// R1 side effect: with both units listed, a Gharalis tank's 20% share is
// measured over the Vehicle's plus Kathris's melee. The real night's Kathris
// tank kept 32.9% to 51.1% of that total (Kathris took 15.8% to 32.1% of the
// boss melee, and its tank also took Vehicle swings), so both stay tank.
// The threshold is inclusive: a Kathris tank holding exactly 20% of the boss
// melee stays tank. From scoring 1.10.4 a pull with two or more units measures
// the share per unit, so at 85:15 he holds 100% of Kathris's melee (28
// straight swings) and stays tank too (rules/raid/scoring.json fights).
func TestHyjalGharalisTankShareOverBothUnits(t *testing.T) {
	c := testConfig(t)
	for _, tc := range []struct {
		vehicle, kathris int64
		kathrisRole      string
	}{
		{70, 30, "tank"}, // the real night's kill and its 4th pull: about 68:32 and 69:31
		{80, 20, "tank"}, // exactly the threshold
		{85, 15, "tank"}, // 15% of the pull, but all of Kathris's melee: the per-unit rule keeps him
	} {
		raw := hyjalGharalisTanksLog(t, tc.vehicle, tc.kathris)
		nights, err := Build(bytes.NewReader(raw), nil, c, Options{Engine: "test", PackFormats: []int{}})
		if err != nil {
			t.Fatal(err)
		}
		if len(nights) != 1 || nights[0].Status != StatusPublished {
			t.Fatalf("%d:%d nights=%d %+v", tc.vehicle, tc.kathris, len(nights), nights)
		}
		var night struct {
			Fights []struct {
				ID          string `json:"id"`
				EncounterID int64  `json:"encounterId"`
			} `json:"fights"`
			Players map[string]struct {
				Fights map[string]struct {
					Role string `json:"role"`
				} `json:"fights"`
			} `json:"players"`
		}
		if err := json.Unmarshal(nights[0].File.Bytes, &night); err != nil {
			t.Fatal(err)
		}
		if len(night.Fights) != 1 || night.Fights[0].EncounterID != 3345 {
			t.Fatalf("%d:%d fights=%+v", tc.vehicle, tc.kathris, night.Fights)
		}
		id := night.Fights[0].ID
		got := map[string]string{}
		for _, name := range []string{hyjalTank.Name, "SampleK-TestRealm", hyjalDps.Name} {
			got[name] = night.Players[name].Fights[id].Role
		}
		want := map[string]string{hyjalTank.Name: "tank", "SampleK-TestRealm": tc.kathrisRole, hyjalDps.Name: "dps"}
		if !maps.Equal(got, want) {
			t.Errorf("%d:%d roles=%v, want %v", tc.vehicle, tc.kathris, got, want)
		}
	}
}
