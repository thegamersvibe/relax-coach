package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// One invented boss kill: the player's own talent snapshot at encounter start,
// one spell hit on the boss, and every landed boss swing taken by the player.
func tankSpecLog(t *testing.T, talents [][3]int64) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
	line(1000, "ENCOUNTER_START", fixture.Number(700001), fixture.Text("Practice Keeper"), "1", "40", "555")
	line(1001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24), Talents: talents})...)
	fields := append(fixture.Actor(p), fixture.Actor(boss)...)
	fields = append(fields, "900001", fixture.Text("Practice Bolt"), "0x4")
	line(29999, "SPELL_CAST_SUCCESS", fields...)
	fields = append(fields, fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	fields = append(fields, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
	line(30000, "SPELL_DAMAGE", fields...)
	swing := append(fixture.Actor(boss), fixture.Actor(p)...)
	swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
	line(31000, "SWING_DAMAGE_LANDED", swing...)
	line(61000, "ENCOUNTER_END", fixture.Number(700001), fixture.Text("Practice Keeper"), "1", "40", "1", "60000")
	line(400000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// 31 points in one tab of the real talent table for a class tree.
func tankSpecTalents(t *testing.T, c cfg.Config, tree string, tab int) [][3]int64 {
	t.Helper()
	var out [][3]int64
	total := int64(31)
	for _, node := range c.TalentNodes.Trees[tree].Tabs[tab].Nodes {
		if rank := min(total, c.TalentNodes.MaxRanks[node]); rank > 0 {
			out = append(out, [3]int64{node, 1, rank})
			total -= rank
		}
	}
	if total != 0 {
		t.Fatal("synthetic tab cannot hold 31 points")
	}
	return out
}

// The worker wires specs.json tank_capable like the native path: a known
// tank-capable spec (arms) still tanks on the melee share; a known spec that
// can never tank (frost mage) does not. Unknown spec with no class evidence:
// the share alone makes no tank on a raid (ruling: only a tank-capable class
// lets the share decide; measured_tank_kind_test.go covers those classes).
func TestEngineTankCapableSpecGate(t *testing.T) {
	c := rules(t)
	for _, tc := range []struct {
		name, spec, role string
		talents          [][3]int64
	}{
		{"arms warrior", "WARRIOR.arms", "tank", tankSpecTalents(t, c, "1117", 0)},
		{"frost mage", "MAGE.frost", "dps", tankSpecTalents(t, c, "1112", 2)},
		{"unknown spec and class", "", "dps", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runs, e := Analyze(context.Background(), bytes.NewReader(tankSpecLog(t, tc.talents)), c)
			if e != nil || len(runs) != 1 {
				t.Fatalf("runs=%d err=%v", len(runs), e)
			}
			var night struct {
				Players map[string]struct {
					Fights map[string]struct {
						Role   string  `json:"role"`
						SpecID *string `json:"specId"`
					} `json:"fights"`
				} `json:"players"`
			}
			if e = json.Unmarshal(runs[0].Night.Bytes, &night); e != nil {
				t.Fatal(e)
			}
			rows := night.Players["SampleA-TestRealm"].Fights
			if len(rows) != 1 {
				t.Fatalf("fight rows=%d", len(rows))
			}
			for _, row := range rows {
				spec := ""
				if row.SpecID != nil {
					spec = *row.SpecID
				}
				if row.Role != tc.role || spec != tc.spec {
					t.Fatalf("role=%q spec=%q want %q %q", row.Role, spec, tc.role, tc.spec)
				}
			}
		})
	}
}
