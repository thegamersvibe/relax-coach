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

// One boss kill then one trash pull: SampleK-TestRealm takes every boss swing
// and only deals damage on trash; SampleL-TestRealm deals damage on the boss
// and takes every trash swing. dungeon uses the listed dungeon (329, group 5);
// otherwise an unlisted instance with a raid-sized group (a raid run).
func trashKindLog(t *testing.T, dungeon bool) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 3, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	tank := model.Actor{ID: "Player-999-FA001ABD", Name: "SampleK-TestRealm", Flags: 0x511}
	peer := model.Actor{ID: "Player-999-FA001ABE", Name: "SampleL-TestRealm", Flags: 0x512}
	boss := model.Actor{ID: "Creature-0-0-0-0-700002-00000001", Name: "Practice Warden", Flags: 0xa48}
	npc := model.Actor{ID: "Creature-0-0-0-0-700003-00000002", Name: "Practice Brute", Flags: 0xa48}
	swing := func(ms int64, src, dst model.Actor, amount int64) {
		f := append(append(fixture.Actor(src), fixture.Actor(dst)...), fixture.Advanced(model.Event{InfoUnit: src.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		for _, v := range []int64{amount, amount, -1, 1, 0, 0, 0, 0, 0, 0} {
			f = append(f, fixture.Number(v))
		}
		line(ms, "SWING_DAMAGE_LANDED", f...)
	}
	instance, group := int64(555), int64(10)
	if dungeon {
		instance, group = 329, 5
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", fixture.Number(instance), fixture.Text("Synthetic Hall"), "1")
	line(1000, "ENCOUNTER_START", fixture.Number(700002), fixture.Text(boss.Name), "1", fixture.Number(group), fixture.Number(instance))
	// The tank's class (a warrior cast): on raids an unknown spec needs a
	// tank-capable class before the melee share makes a tank.
	line(1500, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(tank), fixture.Actor(model.Actor{})...), fixture.Number(20569), fixture.Text("Invented Class Cast"), "0x1")...)
	swing(2000, tank, boss, 300)
	swing(3000, peer, boss, 200)
	swing(4000, boss, tank, 400)
	line(61000, "ENCOUNTER_END", fixture.Number(700002), fixture.Text(boss.Name), "1", fixture.Number(group), "1", "60000")
	swing(200000, tank, npc, 110)
	swing(200001, peer, npc, 110)
	swing(201000, npc, peer, 400)
	line(400000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// Worker path: a raid's trash fight follows the night role (the boss tank is
// tank on trash, the trash melee-taker returns to dps). The worker scores raid
// runs only, so a dungeon run produces no night here; the dungeon rule itself
// is pinned in the fights layer and on the desktop page path.
func TestEngineTrashNightRoleRaidOnly(t *testing.T) {
	c := rules(t)
	runs, e := Analyze(context.Background(), bytes.NewReader(trashKindLog(t, true)), c)
	if e != nil || len(runs) != 0 {
		t.Fatalf("dungeon: runs=%d err=%v, want no worker night", len(runs), e)
	}
	runs, e = Analyze(context.Background(), bytes.NewReader(trashKindLog(t, false)), c)
	if e != nil || len(runs) != 1 {
		t.Fatalf("raid: runs=%d err=%v", len(runs), e)
	}
	var night struct {
		Kind   string `json:"kind"`
		Fights []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		} `json:"fights"`
		Players map[string]struct {
			Fights map[string]struct {
				Role string `json:"role"`
			} `json:"fights"`
		} `json:"players"`
	}
	if e = json.Unmarshal(runs[0].Night.Bytes, &night); e != nil {
		t.Fatal(e)
	}
	trash := ""
	for _, f := range night.Fights {
		if f.Type != "boss" {
			trash = f.ID
		}
	}
	if night.Kind != "raid" || trash == "" || len(night.Fights) != 2 {
		t.Fatalf("kind=%q fights=%d trash=%q", night.Kind, len(night.Fights), trash)
	}
	if got := night.Players["SampleK-TestRealm"].Fights[trash].Role; got != "tank" {
		t.Errorf("boss tank on trash role=%q, want tank (night role)", got)
	}
	if got := night.Players["SampleL-TestRealm"].Fights[trash].Role; got != "dps" {
		t.Errorf("trash melee-taker role=%q, want dps (night role)", got)
	}
}
