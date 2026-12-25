package pipeline

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// labelUnit is one boss unit of a labelled kill: its GUID never changes, its
// display label does. Its tank takes every swing it lands.
type labelUnit struct {
	guid, label  string
	maxHP, swing int64
	tank         model.Actor
}

// labelKill is an invented single boss kill: every tank casts a warrior
// spell, every dps a hunter spell, and dps i deals (i+2)*100 per shot to each
// unit. Only the labels (unit names, encounter name) differ between runs.
type labelKill struct {
	zone, encounter  int64
	encounterLabel   string
	tanks, dps       []model.Actor
	units            []labelUnit
	groupSize, shots int64
}

func (k labelKill) log(t *testing.T) []byte {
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
	cast := func(ms int64, p model.Actor, id int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(p), fixture.Actor(model.Actor{})...), fixture.Number(id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	zone, size, enc := fixture.Number(k.zone), fixture.Number(k.groupSize), fixture.Number(k.encounter)
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", zone, fixture.Text("Synthetic Zone"), "0")
	line(1000, "ENCOUNTER_START", enc, fixture.Text(k.encounterLabel), "0", size, zone)
	for _, p := range k.tanks {
		cast(1500, p, 20569)
	}
	for _, p := range k.dps {
		cast(1500, p, 75)
	}
	shot := []fixture.Field{fixture.Number(900401), fixture.Text("Invented Shot"), "0x1"}
	end := int64(2000)
	for i := int64(0); i < k.shots; i++ {
		ms := 2000 + i*2000
		end = ms
		for j, u := range k.units {
			unit := model.Actor{ID: u.guid, Name: u.label, Flags: 0xa48}
			off := int64(j) * 100
			hit(ms+off, "SWING_DAMAGE_LANDED", unit, u.tank, unit, u.maxHP, u.swing)
			hit(ms+off+10, "SWING_DAMAGE_LANDED", u.tank, unit, u.tank, 10000, 50)
			for d, p := range k.dps {
				hit(ms+off+20+int64(d), "SPELL_DAMAGE", p, unit, unit, u.maxHP, int64(d+2)*100, shot...)
			}
		}
	}
	line(end+3000, "ENCOUNTER_END", enc, fixture.Text(k.encounterLabel), "0", size, "1", fixture.Number(end+2000))
	line(end+200000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// labelResult is what a labelled kill must keep whatever the labels say.
type labelResult struct {
	BossUnits  []string
	BossDamage map[string]int64
	Roles      map[string]string
	Scores     map[string]string // night (raid) or run (dungeon) score
	Ranks      map[string]int64
	Unranked   map[string]string
}

func labelRun(t *testing.T, raw []byte, encounter int64) labelResult {
	t.Helper()
	return labelRunWith(t, testConfig(t), raw, encounter)
}

func labelRunWith(t *testing.T, c cfg.Config, raw []byte, encounter int64) labelResult {
	t.Helper()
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
	out := labelResult{BossDamage: map[string]int64{}, Roles: map[string]string{}, Scores: map[string]string{}, Ranks: map[string]int64{}, Unranked: map[string]string{}}
	for _, run := range res.Runs {
		for _, f := range run.Fights {
			if f.Boss && f.EncounterID == encounter {
				out.BossUnits = f.BossUnits
			}
		}
	}
	nights, err := Build(bytes.NewReader(raw), nil, c, Options{Engine: "test", PackFormats: []int{}})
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
			Night *struct {
				Score          json.RawMessage `json:"score"`
				Rank           *int64          `json:"rank"`
				UnrankedReason string          `json:"unrankedReason"`
			} `json:"night"`
			Run *struct {
				Score json.RawMessage `json:"score"`
			} `json:"run"`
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
	if len(night.Fights) != 1 || night.Fights[0].EncounterID != encounter {
		t.Fatalf("fights=%+v", night.Fights)
	}
	id := night.Fights[0].ID
	for name, p := range night.Players {
		f := p.Fights[id]
		out.Roles[name] = f.Role
		if f.Parts.Output != nil {
			out.BossDamage[name] = f.Parts.Output.Evidence.Counts["boss_damage"]
		}
		switch {
		case p.Night != nil:
			out.Scores[name] = string(p.Night.Score)
			if p.Night.Rank != nil {
				out.Ranks[name] = *p.Night.Rank
			}
			if p.Night.UnrankedReason != "" {
				out.Unranked[name] = p.Night.UnrankedReason
			}
		case p.Run != nil:
			out.Scores[name] = string(p.Run.Score)
		}
	}
	return out
}

func labelPlayers(prefix string, n int, flags uint32) []model.Actor {
	out := make([]model.Actor, n)
	for i := range out {
		out[i] = model.Actor{ID: "Player-999-FA0C" + prefix + string(rune('0'+i)), Name: "Sample" + prefix + string(rune('0'+i)) + "-TestRealm", Flags: flags}
	}
	return out
}

// checkLabels builds the English kill and the relabelled kill and requires the
// same boss units, boss damage, roles, scores and ranks, with every player
// scored, and on a raid every player ranked (a dungeon run has no rank).
func checkLabels(t *testing.T, english, local labelKill, wantUnits []string, raid bool) {
	t.Helper()
	en, loc := labelRun(t, english.log(t), english.encounter), labelRun(t, local.log(t), local.encounter)
	for _, run := range []struct {
		name string
		got  labelResult
	}{{"english", en}, {"localized", loc}} {
		if !slices.Equal(run.got.BossUnits, wantUnits) {
			t.Errorf("%s boss units=%v, want %v", run.name, run.got.BossUnits, wantUnits)
		}
		for _, p := range english.dps {
			want := int64(0)
			for d, q := range english.dps {
				if q == p {
					want = int64(d+2) * 100 * english.shots * int64(len(english.units))
				}
			}
			if got := run.got.BossDamage[p.Name]; got != want {
				t.Errorf("%s %s boss damage=%d, want %d", run.name, p.Name, got, want)
			}
		}
		for _, p := range english.tanks {
			if run.got.Roles[p.Name] != "tank" {
				t.Errorf("%s %s role=%q, want tank", run.name, p.Name, run.got.Roles[p.Name])
			}
		}
		players := len(english.tanks) + len(english.dps)
		scored := 0
		for _, s := range run.got.Scores {
			if s != "" && s != "null" {
				scored++
			}
		}
		if scored != players {
			t.Errorf("%s scored %d of %d: %v", run.name, scored, players, run.got.Scores)
		}
		if ranked := len(run.got.Ranks); raid && (ranked != players || len(run.got.Unranked) != 0) {
			t.Errorf("%s ranked %d of %d, unranked %v", run.name, ranked, players, run.got.Unranked)
		}
	}
	if !maps.Equal(en.Roles, loc.Roles) || !maps.Equal(en.Scores, loc.Scores) || !maps.Equal(en.Ranks, loc.Ranks) || !maps.Equal(en.BossDamage, loc.BossDamage) {
		t.Errorf("labels changed the result:\nenglish   %+v\nlocalized %+v", en, loc)
	}
}

// A boss unit is its NPC id; its name is a display label. A client in another
// language logs the same GUIDs under other names, and the night must not
// change: Gharalis 3345 keeps both boss units (Vehicle- 250075 and Kathris
// 254472), the boss damage, both tanks and every rank.
func TestBossUnitLabelsGharalis(t *testing.T) {
	tanks, dps := labelPlayers("T", 2, 0x511), labelPlayers("D", 4, 0x512)
	kill := func(encounter, vehicle, kathris string) labelKill {
		return labelKill{zone: 2981, encounter: 3345, encounterLabel: encounter, tanks: tanks, dps: dps, groupSize: 20, shots: 28,
			units: []labelUnit{
				{guid: "Vehicle-0-0-0-0-250075-00000002", label: vehicle, maxHP: 1000000, swing: 700, tank: tanks[0]},
				{guid: "Creature-0-0-0-0-254472-00000003", label: kathris, maxHP: 2000000, swing: 300, tank: tanks[1]},
			}}
	}
	want := []string{"Creature-0-0-0-0-254472-00000003", "Vehicle-0-0-0-0-250075-00000002"}
	english := kill("Gharalis the Abyssal", "Gharalis the Abyssal", "Kathris")
	for _, tc := range []struct{ name, encounter, vehicle, kathris string }{
		{"both units", "Gharalis l'Abyssal", "Gharalis l'Abyssal", "Kathris la Rôdeuse"},
		{"vehicle only", "Gharalis the Abyssal", "Гаралис Бездонный", "Kathris"},
		{"kathris only", "Gharalis the Abyssal", "Gharalis the Abyssal", "카트리스"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkLabels(t, english, kill(tc.encounter, tc.vehicle, tc.kathris), want, true)
		})
	}
}

// Balnazzar 478 (Stratholme 329) names its boss units too: the real logs show
// one unit, NPC 10812, which a localized client labels differently. Stratholme
// is a dungeon, so the run is scored but not ranked.
func TestBossUnitLabelsBalnazzar(t *testing.T) {
	tanks, dps := labelPlayers("U", 1, 0x511), labelPlayers("E", 4, 0x512)
	kill := func(encounter, unit string) labelKill {
		return labelKill{zone: 329, encounter: 478, encounterLabel: encounter, tanks: tanks, dps: dps, groupSize: 5, shots: 28,
			units: []labelUnit{{guid: "Creature-0-0-0-0-10812-00000004", label: unit, maxHP: 1500000, swing: 500, tank: tanks[0]}}}
	}
	checkLabels(t, kill("Balnazzar", "Grand Crusader Dathrohan"), kill("Balnazzar", "Großkreuzzügler Dathrohan"),
		[]string{"Creature-0-0-0-0-10812-00000004"}, false)
}
