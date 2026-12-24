package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Independently invented wire rows, never a captured or anonymized player log.
func syntheticLog(t *testing.T, damage bool, extraBoss bool, laterDamage ...bool) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	for i := int64(0); i < 1+boolInt(extraBoss); i++ {
		offset := i * 180000
		line(offset+1000, "ENCOUNTER_START", fixture.Number(700001+i), fixture.Text("Practice Keeper"), "1", "40", "555")
		line(offset+1001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
		fields := append(fixture.Actor(p), fixture.Actor(boss)...)
		fields = append(fields, "900001", fixture.Text("Practice Bolt"), "0x4")
		complete := damage
		if i > 0 && len(laterDamage) > 0 {
			complete = laterDamage[0]
		}
		if complete {
			line(offset+29999, "SPELL_CAST_SUCCESS", fields...)
			fields = append(fields, fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
			fields = append(fields, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
			line(offset+30000, "SPELL_DAMAGE", fields...)
			swing := append(fixture.Actor(boss), fixture.Actor(p)...)
			swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
			line(offset+31000, "SWING_DAMAGE_LANDED", swing...)
		} else {
			fields = append(fields, "BUFF")
			line(offset+30000, "SPELL_AURA_APPLIED", fields...)
		}
		line(offset+61000, "ENCOUNTER_END", fixture.Number(700001+i), fixture.Text("Practice Keeper"), "1", "40", "1", "60000")
	}
	line(400000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}
func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// Parse the unchanged shipped rules once per test binary: under -race that
// load took about half of this package's attributed CPU time. Every caller still
// owns a detached Snapshot, so test-local edits cannot leak into another case.
var loadShippedRules = sync.OnceValues(func() (*cfg.Config, error) {
	return cfg.Load("../../../rules/raid")
})

func rules(t *testing.T) cfg.Config {
	t.Helper()
	c, e := loadShippedRules()
	if e != nil {
		t.Fatal(e)
	}
	return c.Snapshot()
}
func TestEngineUsesRealNightWriterAndExactMembership(t *testing.T) {
	raw := syntheticLog(t, true, false)
	runs, e := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if e != nil || len(runs) != 1 {
		t.Fatalf("runs=%d err=%v", len(runs), e)
	}
	a := runs[0]
	if !a.Advanced || a.Bosses != 1 || len(a.Night.Bytes) == 0 || a.CoverageSum == 0 {
		t.Fatalf("missing engine facts: bosses=%d coverage=%d advanced=%t", a.Bosses, a.CoverageSum, a.Advanced)
	}
	var night map[string]any
	if e = json.Unmarshal(a.Night.Bytes, &night); e != nil {
		t.Fatal(e)
	}
	if night["nightId"] != a.NightID || night["sourceLog"].(map[string]any)["sha256"] != sum(raw) {
		t.Fatal("writer source/identity mismatch")
	}
	if a.matches(strings.Repeat("c", 64)) {
		t.Fatal("trusted client-declared membership")
	}
	if !a.matches(a.NightID) {
		t.Fatal("real membership refused")
	}
	if out := os.Getenv("RAID_WORKER_FIXTURE_DIR"); out != "" {
		if e = os.MkdirAll(out, 0700); e != nil {
			t.Fatal(e)
		}
		for name, data := range map[string][]byte{"full.log": raw, "night.json": a.Night.Bytes, "thin.log": syntheticLog(t, false, false)} {
			if e = os.WriteFile(filepath.Join(out, name), data, 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
}
func TestReferenceMostCompleteThenExactMeanCoverageThenHash(t *testing.T) {
	a := Analysis{Bosses: 2, CoverageSum: 50, CoverageCount: 2, RawHash: strings.Repeat("b", 64)}
	b := Analysis{Bosses: 1, CoverageSum: 100, CoverageCount: 1, RawHash: strings.Repeat("a", 64)}
	if !a.better(b) {
		t.Fatal("boss count did not win")
	}
	b.Bosses = 2
	if a.better(b) {
		t.Fatal("coverage ignored")
	}
	a.CoverageSum = 200
	if a.better(b) {
		t.Fatal("deterministic lower hash tie-break ignored")
	}
}
func TestEngineBudgetRefusesWithoutPartialOutput(t *testing.T) {
	raw := bytes.Repeat(syntheticLog(t, true, false), 20000)
	runs, e := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if e != ErrParseBudget || len(runs) != 0 {
		t.Fatalf("partial output admitted: %d %v", len(runs), e)
	}
}
