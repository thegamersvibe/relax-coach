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

// Two boss kills, no talent lines (every spec unknown). Boss one: SampleM (a
// warrior by its cast) takes five 100-damage swings, SampleN ONE 300-damage
// swing: 37.5% of the boss melee damage, 1 of 6 swings. Boss two: the boss's
// only swings hit SampleM for 0 damage. peerSpell is SampleN's class cast
// (0: no class evidence). kind: listed dungeon 329 (group 5), an unlisted
// instance with 5 players (unknown) or with 10 (raid).
func measuredKindLog(t *testing.T, kind model.RunKind, peerSpell int64) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 4, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	tank := model.Actor{ID: "Player-999-FA001AC1", Name: "SampleM-TestRealm", Flags: 0x511}
	peer := model.Actor{ID: "Player-999-FA001AC2", Name: "SampleN-TestRealm", Flags: 0x512}
	bossOne := model.Actor{ID: "Creature-0-0-0-0-700011-00000001", Name: "Practice Share Warden", Flags: 0xa48}
	bossTwo := model.Actor{ID: "Creature-0-0-0-0-700012-00000002", Name: "Practice Absorbed Warden", Flags: 0xa48}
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
	instance, group := int64(557), int64(10)
	switch kind {
	case model.RunDungeon:
		instance, group = 329, 5
	case model.RunUnknown:
		group = 5
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", fixture.Number(instance), fixture.Text("Synthetic Share Hall"), "1")
	line(1000, "ENCOUNTER_START", fixture.Number(700011), fixture.Text(bossOne.Name), "1", fixture.Number(group), fixture.Number(instance))
	cast(1500, tank, 20569)
	if peerSpell != 0 {
		cast(1600, peer, peerSpell)
	}
	swing(2000, tank, bossOne, 300)
	swing(3000, peer, bossOne, 200)
	for i := int64(0); i < 5; i++ {
		swing(4000+i, bossOne, tank, 100)
	}
	swing(5000, bossOne, peer, 300)
	line(61000, "ENCOUNTER_END", fixture.Number(700011), fixture.Text(bossOne.Name), "1", fixture.Number(group), "1", "60000")
	line(200000, "ENCOUNTER_START", fixture.Number(700012), fixture.Text(bossTwo.Name), "1", fixture.Number(group), fixture.Number(instance))
	swing(201000, tank, bossTwo, 300)
	swing(202000, peer, bossTwo, 200)
	swing(203000, bossTwo, tank, 0)
	swing(204000, bossTwo, tank, 0)
	line(260000, "ENCOUNTER_END", fixture.Number(700012), fixture.Text(bossTwo.Name), "1", fixture.Number(group), "1", "60000")
	line(400000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// Worker path: the melee-damage share tank rule is raid-only. The worker
// scores raid runs only, so a dungeon or unknown-kind run produces no night
// (its roles are pinned on the fights layer and the desktop page). On a raid
// with no talent data the share makes a tank only for a tank-capable class:
// a hunter or a player with no class evidence stays dps, a warrior or druid
// is tank. The boss whose swings did 0 damage keeps the raid share result.
func TestEngineMeasuredTankRuleRaidOnly(t *testing.T) {
	c := rules(t)
	for _, kind := range []model.RunKind{model.RunDungeon, model.RunUnknown} {
		runs, e := Analyze(context.Background(), bytes.NewReader(measuredKindLog(t, kind, 20569)), c)
		if e != nil || len(runs) != 0 {
			t.Fatalf("%v: runs=%d err=%v, want no worker night", kind, len(runs), e)
		}
	}
	for _, tc := range []struct {
		name  string
		spell int64
		want  string
	}{{"hunter", 75, "dps"}, {"unknown class", 0, "dps"}, {"warrior", 20569, "tank"}, {"druid", 9841, "tank"}} {
		runs, e := Analyze(context.Background(), bytes.NewReader(measuredKindLog(t, model.RunRaid, tc.spell)), c)
		if e != nil || len(runs) != 1 {
			t.Fatalf("%s: runs=%d err=%v", tc.name, len(runs), e)
		}
		var night struct {
			Kind   string `json:"kind"`
			Fights []struct {
				ID string `json:"id"`
			} `json:"fights"`
			Players map[string]struct {
				Fights map[string]struct {
					Role string `json:"role"`
				} `json:"fights"`
			} `json:"players"`
		}
		if e = json.Unmarshal(runs[0].Night.Bytes, &night); e != nil || night.Kind != "raid" || len(night.Fights) != 2 {
			t.Fatalf("%s: kind=%q fights=%d err=%v", tc.name, night.Kind, len(night.Fights), e)
		}
		one, two := night.Fights[0].ID, night.Fights[1].ID
		if got := night.Players["SampleN-TestRealm"].Fights[one].Role; got != tc.want {
			t.Errorf("%s: share taker role=%q, want %q", tc.name, got, tc.want)
		}
		if got := night.Players["SampleM-TestRealm"].Fights[one].Role; got != "tank" {
			t.Errorf("%s: warrior tank role=%q, want tank", tc.name, got)
		}
		if got := night.Players["SampleM-TestRealm"].Fights[two].Role; got != "dps" {
			t.Errorf("%s: 0-damage boss role=%q, want dps (raid share rule unchanged)", tc.name, got)
		}
	}
}
