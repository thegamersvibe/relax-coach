package pipeline

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// barrowHeldLog is an invented 3489 kill where a warrior (Defensive Stance
// cast 20569) holds the melee unit 271308: it swings at him 20 times. The
// caster 259902 (5M max health) takes the players' damage. Each dps hits the
// caster 20 times for 200; with split, the first dps puts 10 of his 20 hits
// on the melee unit instead.
func barrowHeldLog(t *testing.T, dps []model.Actor, split bool) []byte {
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
	for _, p := range dps {
		cast(1600, p, 75)
	}
	for i := int64(0); i < 20; i++ {
		ms := 2000 + i*2000
		f := append(pair(melee, barrowTank), adv(melee, 900000, 1000000)...)
		line(ms, "SWING_DAMAGE_LANDED", append(f, nums(100, 100, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
		f = append(pair(barrowTank, caster), adv(caster, 4000000, 5000000)...)
		line(ms+10, "SWING_DAMAGE_LANDED", append(f, nums(50, 50, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
		for _, p := range dps {
			f := append(append(pair(p, caster), fixture.Number(900401), fixture.Text("Invented Shot"), "0x1"), adv(caster, 4000000, 5000000)...)
			if split && p.ID == dps[0].ID && i < 10 {
				f = append(append(pair(p, melee), fixture.Number(900401), fixture.Text("Invented Shot"), "0x1"), adv(melee, 900000, 1000000)...)
			}
			line(ms+20, "SPELL_DAMAGE", append(append(f, nums(200, 200, -1, 1, 0, 0, 0, 0, 0, 0)...), "ST")...)
		}
	}
	line(60000, "UNIT_DIED", append(pair(model.Actor{}, caster), "0")...)
	line(61000, "ENCOUNTER_END", "3489", fixture.Text("Synthetic Spinner"), "243", "20", "1", "60000")
	line(200000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

type heldPart struct {
	Score       json.Number `json:"score"`
	Provisional bool        `json:"provisional"`
	Evidence    struct {
		Counts map[string]int64 `json:"counts"`
	} `json:"evidence"`
}

type heldRow struct {
	Role     string               `json:"role"`
	Score    json.Number          `json:"score"`
	Coverage json.Number          `json:"coverage"`
	Parts    map[string]*heldPart `json:"parts"`
}

// heldRows builds the night and returns each player's 3489 fight row.
func heldRows(t *testing.T, raw []byte) map[string]heldRow {
	t.Helper()
	nights, err := Build(bytes.NewReader(raw), nil, testConfig(t), Options{Engine: "test", PackFormats: []int{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(nights) != 1 || nights[0].Status != StatusPublished {
		t.Fatalf("nights=%d %+v", len(nights), nights)
	}
	var night struct {
		Fights []struct {
			ID          string `json:"id"`
			EncounterID int64  `json:"encounterId"`
		} `json:"fights"`
		Players map[string]struct {
			Fights map[string]heldRow `json:"fights"`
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
	out := map[string]heldRow{}
	for name, p := range night.Players {
		if r, ok := p.Fights[id]; ok {
			out[name] = r
		}
	}
	return out
}

// dpsOutput is what a row's 3489 Output says (present or absent, its score,
// the peer count, the provisional flag), plus the row's role and fight score.
type dpsOutput struct {
	role        string
	present     bool
	output      string
	peers       int64
	provisional bool
	fight       string
}

func outputOf(r heldRow) dpsOutput {
	d := dpsOutput{role: r.Role, fight: r.Score.String()}
	if o := r.Parts["output"]; o != nil {
		d.present, d.output, d.peers, d.provisional = true, o.Score.String(), o.Evidence.Counts["baseline_players"], o.Provisional
	}
	return d
}

// T3 round 2 (owner decision, kept): the player who holds the 3489 melee unit
// is the tank, so he leaves the dps peer group. When he is tank-capable (a
// warrior here) the other dps rows can move: the Output peer baseline, the
// provisional flag and, with one dps left, whether Output exists at all.
// Nights where nobody tanks 271308 stay main's bytes
// (TestBarrow3489NonTankNightIsBaseBytes).
func TestBarrow3489HeldNightMovesTheDpsRows(t *testing.T) {
	t.Run("split: peer baseline 3 to 2, provisional", func(t *testing.T) {
		// Before: a hunter holds 271308, so he stays a dps peer. That night
		// is main's bytes, so these are main's values for SampleD.
		before := heldRows(t, barrowNonTankLog(t, true))
		if got, want := outputOf(before[baseDps.Name]), (dpsOutput{"dps", true, "70.0", 3, false, "75.7"}); got != want {
			t.Fatalf("hunter holder, SampleD: %+v, want %+v", got, want)
		}
		rows := heldRows(t, barrowHeldLog(t, []model.Actor{barrowDps, barrowDps2}, true))
		if r := rows[barrowTank.Name]; r.Role != "tank" || r.Parts["output"] != nil {
			t.Fatalf("holder: role %q output %+v, want a tank row with no Output", r.Role, r.Parts["output"])
		}
		for name, want := range map[string]dpsOutput{
			barrowDps.Name:  {"dps", true, "23.3", 2, true, "53.6"},
			barrowDps2.Name: {"dps", true, "100.0", 2, true, "89.9"},
		} {
			if got := outputOf(rows[name]); got != want {
				t.Errorf("%s: %+v, want %+v", name, got, want)
			}
		}
		if got := rows[barrowDps.Name].Parts["output"].Evidence.Counts["boss_damage"]; got != 2000 {
			t.Errorf("SampleD boss_damage %d, want 2000 (his 10 hits on 271308 are no boss damage)", got)
		}
	})
	t.Run("equal damage: provisional only", func(t *testing.T) {
		rows := heldRows(t, barrowHeldLog(t, []model.Actor{barrowDps, barrowDps2}, false))
		for _, name := range []string{barrowDps.Name, barrowDps2.Name} {
			if got, want := outputOf(rows[name]), (dpsOutput{"dps", true, "70.0", 2, true, "75.7"}); got != want {
				t.Errorf("%s: %+v, want %+v", name, got, want)
			}
		}
	})
	t.Run("single dps: Output leaves, fight 100", func(t *testing.T) {
		rows := heldRows(t, barrowHeldLog(t, []model.Actor{barrowDps}, false))
		if len(rows) != 2 || rows[barrowTank.Name].Role != "tank" {
			t.Fatalf("rows %+v, want the tank and one dps", rows)
		}
		if got, want := outputOf(rows[barrowDps.Name]), (dpsOutput{role: "dps", fight: "100.0"}); got != want {
			t.Fatalf("SampleD: %+v, want %+v (no Output, fight 100)", got, want)
		}
		// With no dps peer, output and activity are not applicable: they
		// leave the coverage denominator rather than count as missing.
		if got := rows[barrowDps.Name].Coverage.String(); got != "0.50" {
			t.Fatalf("SampleD coverage %s, want 0.50 (output and activity not applicable)", got)
		}
	})
}
