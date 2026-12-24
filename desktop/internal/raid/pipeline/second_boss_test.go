package pipeline

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// secondBossRow is one player's row on the pull.
type secondBossRow struct {
	role       string
	flags      []string
	bossDamage int64
	hasOutput  bool
}

// secondBossPull is an invented kill of an encounter with two bosses. The
// first has the most max health (or as much). tankA holds the first and
// holder the second, 20 swings each; the dps deals 500 to the first and 100
// to the second on each of 28 ticks. A second dps on the first gives him the
// role peer his Output needs once both holders are tanks.
func secondBossPull(t *testing.T, encounter, instance, difficulty string, first, second model.Actor, firstMax, secondMax int64, holder model.Actor) map[string]secondBossRow {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 9, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	hit := func(ms int64, event string, src, dst, info model.Actor, max, amount int64, spell ...fixture.Field) {
		f := append(append(append(fixture.Actor(src), fixture.Actor(dst)...), spell...), fixture.Advanced(model.Event{InfoUnit: info.ID, HP: model.Some(max * 9 / 10), HPMax: model.Some(max)})...)
		for _, n := range []int64{amount, amount, -1, 1, 0, 0, 0, 0, 0, 0} {
			f = append(f, fixture.Number(n))
		}
		if len(spell) > 0 {
			f = append(f, "ST")
		}
		line(ms, event, f...)
	}
	cast := func(a model.Actor, id int64) {
		line(1500, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(a), fixture.Actor(model.Actor{})...), fixture.Number(id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	shot := []fixture.Field{fixture.Number(900401), fixture.Text("Invented Shot"), "0x1"}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", fixture.Field(instance), fixture.Text("Synthetic Raid"), fixture.Field(difficulty))
	line(1000, "ENCOUNTER_START", fixture.Field(encounter), fixture.Text("Invented Pair"), fixture.Field(difficulty), "20", fixture.Field(instance))
	cast(multiTankA, 20569) // a warrior cast: both can tank
	cast(multiTankB, 20569)
	cast(multiDps, 75)
	cast(multiOneHit, 75)
	for i := int64(0); i < 20; i++ {
		hit(2000+i*2000, "SWING_DAMAGE_LANDED", first, multiTankA, first, firstMax, 1000)
		hit(2005+i*2000, "SWING_DAMAGE_LANDED", second, holder, second, secondMax, 100)
	}
	for tick := int64(2020); tick < 2020+28*2000; tick += 2000 {
		hit(tick, "SPELL_DAMAGE", multiDps, first, first, firstMax, 500, shot...)
		hit(tick+10, "SPELL_DAMAGE", multiDps, second, second, secondMax, 100, shot...)
		hit(tick+15, "SPELL_DAMAGE", multiOneHit, first, first, firstMax, 400, shot...)
		hit(tick+20, "SWING_DAMAGE_LANDED", multiTankA, first, multiTankA, 10000, 50)
		hit(tick+30, "SWING_DAMAGE_LANDED", multiTankB, second, multiTankB, 10000, 50)
	}
	line(61000, "ENCOUNTER_END", fixture.Field(encounter), fixture.Text("Invented Pair"), fixture.Field(difficulty), "20", "1", "60000")
	line(200000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	nights, err := Build(bytes.NewReader(b.Bytes()), nil, testConfig(t), Options{Engine: "test", PackFormats: []int{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(nights) != 1 || nights[0].Status != StatusPublished {
		t.Fatalf("nights=%d %+v", len(nights), nights)
	}
	var night struct {
		Fights  []struct{ ID string }
		Players map[string]struct {
			Fights map[string]struct {
				Role  string
				Flags []string
				Parts map[string]*struct {
					Evidence struct{ Counts map[string]int64 }
				}
			}
		}
	}
	if err := json.Unmarshal(nights[0].File.Bytes, &night); err != nil {
		t.Fatal(err)
	}
	if len(night.Fights) != 1 {
		t.Fatalf("fights=%+v", night.Fights)
	}
	out := map[string]secondBossRow{}
	for name, p := range night.Players {
		f := p.Fights[night.Fights[0].ID]
		row := secondBossRow{role: f.Role, flags: f.Flags}
		if o := f.Parts["output"]; o != nil {
			row.hasOutput, row.bossDamage = true, o.Evidence.Counts["boss_damage"]
		}
		out[name] = row
	}
	return out
}

// Two encounters have two bosses (scoring 1.12.0): the player who holds the
// second one is a tank, not an off-tank on adds. On 3338 the second is a melee
// unit only, so boss damage stays the first boss's; on 3485 both are bosses
// with the same health and damage to either is boss damage.
func TestSecondBossHolderIsTank(t *testing.T) {
	unit := func(npc, tail string) model.Actor {
		return model.Actor{ID: "Creature-0-0-0-0-" + npc + "-" + tail, Name: "Invented Boss " + tail, Flags: 0xa48}
	}
	for _, tc := range []struct {
		name, encounter, instance, difficulty string
		first, second                         model.Actor
		firstMax, secondMax                   int64
		bossDamage                            int64
	}{
		{"3338", "3338", "2981", "242", unit("250070", "00000031"), unit("265113", "00000032"), 1428900, 1203540, 28 * 500},
		{"3485", "3485", "3052", "243", unit("259905", "00000041"), unit("259906", "00000042"), 582991, 582991, 28 * 600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := secondBossPull(t, tc.encounter, tc.instance, tc.difficulty, tc.first, tc.second, tc.firstMax, tc.secondMax, multiTankB)
			for _, p := range []model.Actor{multiTankA, multiTankB} {
				if r := rows[p.Name]; r.role != "tank" || slices.Contains(r.flags, model.FlagOffTank) || !r.hasOutput {
					t.Errorf("%s: %+v, want a tank with an output part and no off-tank flag", p.Name, r)
				}
			}
			if r := rows[multiDps.Name]; r.role != "dps" || r.bossDamage != tc.bossDamage {
				t.Errorf("dps: %+v, want boss damage %d", r, tc.bossDamage)
			}
			// One tank on both bosses stays the only tank.
			rows = secondBossPull(t, tc.encounter, tc.instance, tc.difficulty, tc.first, tc.second, tc.firstMax, tc.secondMax, multiTankA)
			if a, b := rows[multiTankA.Name].role, rows[multiTankB.Name].role; a != "tank" || b != "dps" {
				t.Errorf("one holder: roles %q and %q, want tank and dps", a, b)
			}
		})
	}
}
