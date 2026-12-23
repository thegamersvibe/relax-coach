package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"reflect"
	"testing"
	"time"
)

var (
	barrowTank = model.Actor{ID: "Player-999-FB0B0001", Name: "SampleT-TestRealm", Flags: 0x511}
	barrowDps  = model.Actor{ID: "Player-999-FB0B0002", Name: "SampleD-TestRealm", Flags: 0x512}
	barrowDps2 = model.Actor{ID: "Player-999-FB0B0003", Name: "SampleE-TestRealm", Flags: 0x512}
)

// barrowMeleeLog is an invented 3489 kill. The caster (npc 259902, 5M max
// health) takes all the players' damage and never swings; the melee unit (npc
// 271308, 1M max health) swings at the warrior tank 20 times. So the
// max-health rule alone picks the caster and sees no boss melee at all.
func barrowMeleeLog(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 9, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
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
	caster := model.Actor{ID: "Creature-0-0-0-0-259902-00000001", Name: "Synthetic Spinner", Flags: 0xa48}
	melee := model.Actor{ID: "Creature-0-0-0-0-271308-00000002", Name: "Synthetic Claw", Flags: 0xa48}
	cast := func(ms int64, src model.Actor, id int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(src), fixture.Actor(model.Actor{})...), fixture.Number(id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "3052", fixture.Text("Synthetic Deeps"), "243")
	line(1000, "ENCOUNTER_START", "3489", fixture.Text("Synthetic Spinner"), "243", "20", "3052")
	cast(1500, barrowTank, 20569)
	cast(1600, barrowDps, 75)
	cast(1600, barrowDps2, 75)
	for i := int64(0); i < 20; i++ {
		ms := 2000 + i*2000
		f := append(pair(melee, barrowTank), adv(melee, 900000, 1000000)...)
		line(ms, "SWING_DAMAGE_LANDED", append(f, nums(100, 100, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
		f = append(pair(barrowTank, caster), adv(caster, 4000000, 5000000)...)
		line(ms+10, "SWING_DAMAGE_LANDED", append(f, nums(50, 50, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
		for _, p := range []model.Actor{barrowDps, barrowDps2} {
			f := append(append(pair(p, caster), fixture.Number(900401), fixture.Text("Invented Shot"), "0x1"), adv(caster, 4000000, 5000000)...)
			line(ms+20, "SPELL_DAMAGE", append(append(f, nums(200, 200, -1, 1, 0, 0, 0, 0, 0, 0)...), "ST")...)
		}
	}
	line(60000, "UNIT_DIED", append(pair(model.Actor{}, caster), "0")...)
	line(61000, "ENCOUNTER_END", "3489", fixture.Text("Synthetic Spinner"), "243", "20", "1", "60000")
	line(200000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// T3 (16 Dec ruling, the 3489 melee unit): encounter 3489 lists the melee
// unit 271308 as a melee unit only. The caster 259902 stays the one boss
// unit (base's damage target set: the dps rows' boss damage, Output and
// aggro read it alone), and the warrior who holds 271308 takes the tank role.
var (
	multiTankA  = model.Actor{ID: "Player-999-FA0C0001", Name: "SampleA-TestRealm", Flags: 0x511}
	multiTankB  = model.Actor{ID: "Player-999-FA0C0002", Name: "SampleB-TestRealm", Flags: 0x512}
	multiRelief = model.Actor{ID: "Player-999-FA0C0003", Name: "SampleR-TestRealm", Flags: 0x512}
	multiOneHit = model.Actor{ID: "Player-999-FA0C0004", Name: "SampleX-TestRealm", Flags: 0x512}
	multiDps    = model.Actor{ID: "Player-999-FA0C0005", Name: "SampleY-TestRealm", Flags: 0x512}
)

// Units of the two encounters by NPC id (rules/raid/encounters-enabled.json).
var (
	duoStorm = model.Actor{ID: "Vehicle-0-0-0-0-250071-00000011", Name: "Invented Storm Unit", Flags: 0xa48}
	duoSyl   = model.Actor{ID: "Creature-0-0-0-0-257638-00000012", Name: "Invented Ranged Unit", Flags: 0xa48}
	batBas   = model.Actor{ID: "Creature-0-0-0-0-250080-00000021", Name: "Invented Commander One", Flags: 0xa48}
	batVael  = model.Actor{ID: "Creature-0-0-0-0-250081-00000022", Name: "Invented Commander Two", Flags: 0xa48}
	batAstr  = model.Actor{ID: "Creature-0-0-0-0-261790-00000023", Name: "Invented Commander Three", Flags: 0xa48}
)

// hyjalMultiUnitLog is an invented night with one 3340 kill and one 3339 kill.
//
// 3340: both units have the same max health (the max-health rule alone picks
// the Creature- unit by its id). The Vehicle swings 12 straight times at
// SampleR (10 each: a short hold, 2.9% of its melee), then 40 straight at
// SampleA (100 each). The Creature swings 6 straight at SampleB, then once at
// SampleX (100 each): SampleB holds 12.4% of both units' melee, SampleX's one
// hit is 1/7 of that unit's melee and 2.1% of both. SampleY deals 500 to the Vehicle and 100 to the Creature per tick.
//
// 3339: three commanders; the first has the most max health. Each swings 20
// straight times (100 each): commander one at SampleB, two at SampleA, three
// at SampleR. SampleY deals 100 to each commander per tick.
func hyjalMultiUnitLog(t *testing.T) []byte {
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
	cast := func(ms int64, a model.Actor, id int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(a), fixture.Actor(model.Actor{})...), fixture.Number(id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	shot := []fixture.Field{fixture.Number(900401), fixture.Text("Invented Shot"), "0x1"}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "2981", fixture.Text("Synthetic Summit"), "242")

	// 3340
	line(1000, "ENCOUNTER_START", "3340", fixture.Text("Invented Duo"), "242", "20", "2981")
	for _, a := range []model.Actor{multiTankA, multiTankB, multiRelief, multiOneHit} {
		cast(1500, a, 20569) // a warrior cast: every one of them can tank
	}
	cast(1500, multiDps, 75)
	const duoMax = 2829222
	ms := int64(2000)
	for i := 0; i < 12; i++ {
		hit(ms, "SWING_DAMAGE_LANDED", duoStorm, multiRelief, duoStorm, duoMax, 10)
		ms += 500
	}
	for i := 0; i < 40; i++ {
		hit(ms, "SWING_DAMAGE_LANDED", duoStorm, multiTankA, duoStorm, duoMax, 100)
		ms += 500
	}
	for i, dst := range []model.Actor{multiTankB, multiTankB, multiTankB, multiTankB, multiTankB, multiTankB, multiOneHit} {
		hit(3010+int64(i)*2000, "SWING_DAMAGE_LANDED", duoSyl, dst, duoSyl, duoMax, 100)
	}
	for tick := int64(2020); tick < 2020+28*2000; tick += 2000 {
		hit(tick, "SPELL_DAMAGE", multiDps, duoStorm, duoStorm, duoMax, 500, shot...)
		hit(tick+10, "SPELL_DAMAGE", multiDps, duoSyl, duoSyl, duoMax, 100, shot...)
		hit(tick+20, "SWING_DAMAGE_LANDED", multiTankA, duoStorm, multiTankA, 10000, 50)
		hit(tick+30, "SWING_DAMAGE_LANDED", multiTankB, duoSyl, multiTankB, 10000, 50)
		hit(tick+40, "SWING_DAMAGE_LANDED", multiRelief, duoStorm, multiRelief, 10000, 50)
		hit(tick+50, "SWING_DAMAGE_LANDED", multiOneHit, duoSyl, multiOneHit, 10000, 50)
	}
	line(61000, "ENCOUNTER_END", "3340", fixture.Text("Invented Duo"), "242", "20", "1", "60000")

	// 3339
	line(300000, "ENCOUNTER_START", "3339", fixture.Text("Invented Battalion"), "242", "20", "2981")
	for _, a := range []model.Actor{multiTankA, multiTankB, multiRelief, multiOneHit} {
		cast(300500, a, 20569)
	}
	cast(300500, multiDps, 75)
	units := []struct {
		u   model.Actor
		max int64
		dst model.Actor
	}{{batBas, 881155, multiTankB}, {batVael, 809710, multiTankA}, {batAstr, 714450, multiRelief}}
	for i := int64(0); i < 20; i++ {
		for j, u := range units {
			hit(301000+i*2000+int64(j)*10, "SWING_DAMAGE_LANDED", u.u, u.dst, u.u, u.max, 100)
		}
	}
	for tick := int64(301100); tick < 301100+28*2000; tick += 2000 {
		for j, u := range units {
			hit(tick+int64(j)*10, "SPELL_DAMAGE", multiDps, u.u, u.u, u.max, 100, shot...)
			hit(tick+int64(j)*10+5, "SWING_DAMAGE_LANDED", u.dst, u.u, u.dst, 10000, 50)
		}
		hit(tick+40, "SWING_DAMAGE_LANDED", multiOneHit, batBas, multiOneHit, 10000, 50)
	}
	line(361000, "ENCOUNTER_END", "3339", fixture.Text("Invented Battalion"), "242", "20", "1", "60000")
	line(500000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

func TestA02WorkerParams(t *testing.T) {
	for _, test := range []struct {
		name string
		raw  []byte
	}{{"boss", hyjalMultiUnitLog(t)}, {"melee", barrowMeleeLog(t)}} {
		t.Run(test.name, func(t *testing.T) {
			c := rules(t)
			app, err := pipeline.Build(bytes.NewReader(test.raw), nil, c, pipeline.Options{Engine: "test", PackFormats: []int{}})
			if err != nil || len(app) != 1 {
				t.Fatal(err, len(app))
			}
			wrk, err := Analyze(context.Background(), bytes.NewReader(test.raw), c)
			if err != nil || len(wrk) != 1 {
				t.Fatal(err, len(wrk))
			}
			type result struct {
				Players map[string]struct {
					Fights map[string]struct {
						Role  string
						Parts map[string]any
						Score any
					}
					Night map[string]any
				}
			}
			var a, b result
			if err = json.Unmarshal(app[0].File.Bytes, &a); err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(wrk[0].Night.Bytes, &b); err != nil {
				t.Fatal(err)
			}
			if len(a.Players) == 0 {
				t.Fatal("no app rows")
			}
			for id, p := range a.Players {
				for f, v := range p.Fights {
					t.Logf("%s role app=%s worker=%s", id, v.Role, b.Players[id].Fights[f].Role)
				}
			}
			if !reflect.DeepEqual(a, b) {
				t.Error("player part, role, score or night difference")
			}
		})
	}
}
