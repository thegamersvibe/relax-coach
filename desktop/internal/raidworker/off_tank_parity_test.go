package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// offTankLog is one raid boss kill: O (protection warrior) holds the boss, P
// (arms warrior, Defensive Stance 71 seeded from COMBATANT_INFO) takes 60% of
// the add melee, D and E are plain damage dealers (an off-tank is no dps
// peer, so D needs E to be compared with).
func offTankLog(t *testing.T, c cfg.Config) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 4, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	tree := c.TalentNodes.Trees["1117"]
	talents := func(tab int) [][3]int64 {
		var out [][3]int64
		left := int64(31)
		for _, node := range tree.Tabs[tab].Nodes {
			if rank := min(left, c.TalentNodes.MaxRanks[node]); rank > 0 {
				out = append(out, [3]int64{node, int64(tab), rank})
				left -= rank
			}
		}
		if tree.Class != "WARRIOR" || left != 0 {
			t.Fatal("synthetic warrior talents do not fit the shipped talent table")
		}
		return out
	}
	nums := func(fields []fixture.Field, values ...int64) []fixture.Field {
		for _, v := range values {
			fields = append(fields, fixture.Number(v))
		}
		return fields
	}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	add := model.Actor{ID: "Creature-0-0-0-0-700002-00000002", Name: "Practice Whelp", Flags: 0xa48}
	o := model.Actor{ID: "Player-999-0F0F0001", Name: "OffparityO-TestRealm", Flags: 0x514}
	p := model.Actor{ID: "Player-999-0F0F0002", Name: "OffparityP-TestRealm", Flags: 0x514}
	d := model.Actor{ID: "Player-999-0F0F0003", Name: "OffparityD-TestRealm", Flags: 0x514}
	e := model.Actor{ID: "Player-999-0F0F0004", Name: "OffparityE-TestRealm", Flags: 0x514}
	swing := func(ms int64, src, dst model.Actor, amount int64) {
		f := append(fixture.Actor(src), fixture.Actor(dst)...)
		f = append(f, fixture.Advanced(model.Event{InfoUnit: dst.ID, HP: model.Some(5000), HPMax: model.Some(10000)})...)
		line(ms, "SWING_DAMAGE_LANDED", nums(f, amount, amount, -1, 1, 0, 0, 0, 0, 0, 0)...)
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "532", fixture.Text("Synthetic Keep"), "3")
	line(1000, "ENCOUNTER_START", fixture.Number(700001), fixture.Text(boss.Name), "3", "10", "532")
	line(1001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: o.ID, Stats: make([]int64, 24), Talents: talents(2)})...)
	line(1001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24), Talents: talents(0),
		Auras: []model.Aura{{CasterID: p.ID, SpellID: 71, Stacks: 1}}})...)
	line(1001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: d.ID, Stats: make([]int64, 24), Talents: talents(1)})...)
	line(1001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: e.ID, Stats: make([]int64, 24), Talents: talents(1)})...)
	for i, src := range []model.Actor{o, p, d, e} {
		ms := int64(2000 + 10*i)
		swing(ms, src, boss, 1000)
		swing(ms+1, src, add, 100)
	}
	for i := int64(0); i < 5; i++ {
		swing(5000+i*5000, boss, o, 1000)
		swing(5001+i*5000, add, p, 1200)
		swing(5002+i*5000, add, o, 800)
	}
	swing(59000, o, boss, 1000)
	swing(59001, p, boss, 1000)
	swing(59002, d, boss, 1000)
	swing(59003, e, boss, 1500)
	line(61000, "ENCOUNTER_END", fixture.Number(700001), fixture.Text(boss.Name), "3", "10", "1", "60000")
	line(400000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// 16 (1.9.11 R2): the worker scores an off-tank pull exactly as the app does:
// the same night JSON minus sourceLog/contentHash.
func TestWorkerParity_OffTank(t *testing.T) {
	c := rules(t)
	raw := offTankLog(t, c)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), c)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs=%d err=%v", len(runs), err)
	}
	var worker, app map[string]any
	if err := json.Unmarshal(runs[0].Night.Bytes, &worker); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(appNight(t, raw, c), &app); err != nil {
		t.Fatal(err)
	}
	// Guard the fixture: P, in stance all pull, is a tank who held only
	// adds and has no output; D is dps with output.
	output := func(name string) (string, any) {
		pl, _ := worker["players"].(map[string]any)[name].(map[string]any)
		for _, f := range pl["fights"].(map[string]any) {
			row := f.(map[string]any)
			return row["role"].(string), row["parts"].(map[string]any)["output"]
		}
		t.Fatalf("no fight row for %s", name)
		return "", nil
	}
	if role, out := output("OffparityP-TestRealm"); role != "tank" || out != nil {
		t.Fatalf("P role=%q output=%v, want an add tank's row without output", role, out)
	}
	if role, out := output("OffparityD-TestRealm"); role != "dps" || out == nil {
		t.Fatalf("D role=%q output=%v, want a dps row with output", role, out)
	}
	for _, k := range []string{"contentHash", "sourceLog"} {
		delete(worker, k)
		delete(app, k)
	}
	if !reflect.DeepEqual(worker, app) {
		t.Fatal("the worker's night differs from the app's beyond contentHash/sourceLog")
	}
}
