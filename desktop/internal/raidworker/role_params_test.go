package raidworker

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A raid run (unlisted instance 558, group 10): one boss kill, then one trash
// pull. SampleR-TestRealm (a warrior by cast, no talents) takes a 500-damage
// boss swing and a 400-damage trash swing. SampleS-TestRealm casts subjectSpell
// (its class), carries the given talent snapshot in both pulls and takes
// bossSwing on the boss and trashSwing on trash (0: no swing). Both deal
// damage in both pulls.
func roleParamsLog(t *testing.T, talents [][3]int64, subjectSpell, bossSwing, trashSwing int64) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 5, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	tank := model.Actor{ID: "Player-999-FA001AD1", Name: "SampleR-TestRealm", Flags: 0x511}
	subject := model.Actor{ID: "Player-999-FA001AD2", Name: "SampleS-TestRealm", Flags: 0x512}
	boss := model.Actor{ID: "Creature-0-0-0-0-700021-00000001", Name: "Practice Wiring Warden", Flags: 0xa48}
	npc := model.Actor{ID: "Creature-0-0-0-0-700022-00000002", Name: "Practice Wiring Brute", Flags: 0xa48}
	swing := func(ms int64, src, dst model.Actor, amount int64) {
		f := append(append(fixture.Actor(src), fixture.Actor(dst)...), fixture.Advanced(model.Event{InfoUnit: src.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		for _, v := range []int64{amount, amount, -1, 1, 0, 0, 0, 0, 0, 0} {
			f = append(f, fixture.Number(v))
		}
		line(ms, "SWING_DAMAGE_LANDED", f...)
	}
	cast := func(ms int64, src model.Actor, spell int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(src), fixture.Actor(model.Actor{})...), fixture.Number(spell), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "558", fixture.Text("Synthetic Wiring Hall"), "1")
	line(1000, "ENCOUNTER_START", fixture.Number(700021), fixture.Text(boss.Name), "1", "10", "558")
	if talents != nil {
		line(1001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: subject.ID, Stats: make([]int64, 24), Talents: talents})...)
	}
	cast(1500, tank, 20569)
	cast(1600, subject, subjectSpell)
	swing(2000, tank, boss, 300)
	swing(3000, subject, boss, 200)
	swing(4000, boss, tank, 500)
	if bossSwing > 0 {
		swing(5000, boss, subject, bossSwing)
	}
	line(61000, "ENCOUNTER_END", fixture.Number(700021), fixture.Text(boss.Name), "1", "10", "1", "60000")
	swing(200000, tank, npc, 110)
	if talents != nil {
		// A fight's spec comes from its own snapshots: repeat it inside the pull.
		line(200000, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: subject.ID, Stats: make([]int64, 24), Talents: talents})...)
	}
	swing(200001, subject, npc, 110)
	swing(201000, npc, tank, 400)
	if trashSwing > 0 {
		swing(202000, npc, subject, trashSwing)
	}
	line(400000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// The worker's own fights.Params wiring for the raid role rule, one case per
// field the app also passes: the talent spec lookup (a known retribution spec
// refuses the share tank although paladins can tank), PrimaryTankSpecs (a
// protection warrior the boss never swings at is a tank there, and on trash,
// where he takes half the melee) and tank_min_melee_damage_share (a warrior taking 100 of 600
// boss melee damage, 16.7%, is below the configured 20%).
func TestEngineRaidRoleParamsWiring(t *testing.T) {
	c := rules(t)
	for _, tc := range []struct {
		name                       string
		talents                    [][3]int64
		spell, bossSwing, trashHit int64
		spec, boss, trash          string
	}{
		{"known non-tank spec in a tank class", tankSpecTalents(t, c, "1100", 2), 19943, 500, 0, "PALADIN.retribution", "dps", "dps"},
		{"primary tank spec is a tank on boss and trash", tankSpecTalents(t, c, "1117", 2), 20569, 0, 400, "WARRIOR.protection", "tank", "tank"},
		{"share between 15% and 20%", nil, 20569, 100, 0, "", "dps", "dps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runs, e := Analyze(context.Background(), bytes.NewReader(roleParamsLog(t, tc.talents, tc.spell, tc.bossSwing, tc.trashHit)), c)
			if e != nil || len(runs) != 1 {
				t.Fatalf("runs=%d err=%v", len(runs), e)
			}
			var night struct {
				Kind   string `json:"kind"`
				Fights []struct {
					ID   string `json:"id"`
					Type string `json:"type"`
				} `json:"fights"`
				Players map[string]struct {
					Fights map[string]struct {
						Role   string  `json:"role"`
						SpecID *string `json:"specId"`
					} `json:"fights"`
				} `json:"players"`
			}
			if e = json.Unmarshal(runs[0].Night.Bytes, &night); e != nil || night.Kind != "raid" || len(night.Fights) != 2 {
				t.Fatalf("kind=%q fights=%d err=%v", night.Kind, len(night.Fights), e)
			}
			rows := night.Players["SampleS-TestRealm"].Fights
			for _, f := range night.Fights {
				want := tc.trash
				if f.Type == "boss" {
					want = tc.boss
					spec := ""
					if s := rows[f.ID].SpecID; s != nil {
						spec = *s
					}
					if spec != tc.spec {
						t.Errorf("boss spec=%q, want %q", spec, tc.spec)
					}
				}
				if got := rows[f.ID].Role; got != want {
					t.Errorf("%s fight: SampleS role=%q, want %q", f.Type, got, want)
				}
				if got := night.Players["SampleR-TestRealm"].Fights[f.ID].Role; got != "tank" {
					t.Errorf("%s fight: SampleR role=%q, want tank", f.Type, got)
				}
			}
		})
	}
}

// The client writes talents at a boss start only. A protection warrior the
// boss never swings at is published as a tank there, so he is one on the
// night's trash too, in the worker's night and in the app's.
func TestSetUpTankIsTankOnTrashWithoutTalents(t *testing.T) {
	c := rules(t)
	raw := roleParamsLog(t, tankSpecTalents(t, c, "1117", 2), 20569, 0, 0)
	var log bytes.Buffer
	snapshots := 0
	for _, line := range bytes.SplitAfter(raw, []byte("\n")) {
		if bytes.Contains(line, []byte("COMBATANT_INFO")) {
			if snapshots++; snapshots > 1 {
				continue
			}
		}
		log.Write(line)
	}
	if snapshots != 2 {
		t.Fatalf("fixture: %d talent snapshots, want 2", snapshots)
	}
	runs, err := Analyze(context.Background(), bytes.NewReader(log.Bytes()), c)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs=%d err=%v", len(runs), err)
	}
	for source, night := range map[string][]byte{"worker": runs[0].Night.Bytes, "app": appNight(t, log.Bytes(), c)} {
		var n struct {
			Players map[string]struct {
				Fights map[string]struct {
					Role string `json:"role"`
				} `json:"fights"`
			} `json:"players"`
		}
		if err := json.Unmarshal(night, &n); err != nil {
			t.Fatal(err)
		}
		rows := n.Players["SampleS-TestRealm"].Fights
		if len(rows) != 2 {
			t.Fatalf("%s: %d pulls, want 2", source, len(rows))
		}
		for id, row := range rows {
			if row.Role != "tank" {
				t.Errorf("%s: pull %s role %q, want tank", source, id, row.Role)
			}
		}
	}
}
