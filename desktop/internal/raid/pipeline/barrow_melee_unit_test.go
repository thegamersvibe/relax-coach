package pipeline

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Encounter 3489 (The Barrow Deeps, instance 3052): the listed boss NPC 259902
// casts and never melees; every boss-side swing comes from NPC 271308.
const (
	barrowCasterNPC = 259902
	barrowMeleeNPC  = 271308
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
func TestBarrow3489MeleeUnitCountsBossSwings(t *testing.T) {
	c := testConfig(t)
	raw := barrowMeleeLog(t)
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
	var units, melee []string
	found := 0
	for _, run := range res.Runs {
		for _, f := range run.Fights {
			if f.Boss && f.EncounterID == 3489 {
				found++
				units, melee = f.BossUnits, f.MeleeUnits
			}
		}
	}
	if want := []string{"Creature-0-0-0-0-259902-00000001"}; found != 1 || !slices.Equal(units, want) {
		t.Fatalf("3489 fights=%d boss units=%v, want %v", found, units, want)
	}
	if want := []string{"Creature-0-0-0-0-271308-00000002"}; !slices.Equal(melee, want) {
		t.Fatalf("3489 melee units=%v, want %v", melee, want)
	}

	nights, err := Build(bytes.NewReader(raw), nil, c, Options{Engine: "test", PackFormats: []int{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(nights) != 1 || nights[0].Status != StatusPublished {
		t.Fatalf("nights=%d %+v", len(nights), nights)
	}
	type part struct {
		Evidence struct {
			Counts map[string]int64 `json:"counts"`
		} `json:"evidence"`
	}
	var night struct {
		Fights []struct {
			ID          string `json:"id"`
			EncounterID int64  `json:"encounterId"`
		} `json:"fights"`
		Players map[string]struct {
			Fights map[string]struct {
				Role  string `json:"role"`
				Parts struct {
					Output    *part `json:"output"`
					Mechanics *part `json:"mechanics"`
				} `json:"parts"`
			} `json:"fights"`
		} `json:"players"`
	}
	if err := json.Unmarshal(nights[0].File.Bytes, &night); err != nil {
		t.Fatal(err)
	}
	id := ""
	for _, f := range night.Fights {
		if f.EncounterID == 3489 {
			id = f.ID
		}
	}
	if id == "" {
		t.Fatalf("no 3489 fight in %+v", night.Fights)
	}
	tank := night.Players[barrowTank.Name].Fights[id]
	if tank.Role != "tank" {
		t.Fatalf("tank role=%q, want tank (he holds the melee unit)", tank.Role)
	}
	// boss_swings_taken is the aggro path's count: boss units only.
	if tank.Parts.Mechanics == nil || tank.Parts.Mechanics.Evidence.Counts["boss_swings_taken"] != 0 {
		t.Fatalf("tank mechanics: %+v, want boss_swings_taken 0 (the melee unit is no boss unit)", tank.Parts.Mechanics)
	}
	dps := night.Players[barrowDps.Name].Fights[id]
	if dps.Parts.Output == nil || dps.Parts.Output.Evidence.Counts["boss_damage"] != 4000 {
		t.Fatalf("dps output: %+v, want boss_damage 4000 (all to the caster)", dps.Parts.Output)
	}
}
