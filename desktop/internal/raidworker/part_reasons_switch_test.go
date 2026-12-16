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
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// workerPartReasonsLog is one raid kill of encounter 3062 by six players. The
// first is a feral druid (31 talent points in the feral tab) whose form is
// unclear on the pull (13 Dec 3483 shape: bear about 52%, cat about 46%), so
// his output is not applicable on his only pull (N3) and his night is the r3
// all-unclear case. Synthetic names only.
func workerPartReasonsLog(t *testing.T, c cfg.Config) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 1, 2, 20, 0, 0, 0, time.UTC)
	write := func(delta time.Duration, event string, fields ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&raw, at.Add(delta), 4, event, fields...); err != nil {
			t.Fatal(err)
		}
	}
	var feral [][3]int64
	left := int64(31)
	tree := c.TalentNodes.Trees["1089"]
	for _, node := range tree.Tabs[1].Nodes {
		if rank := min(left, c.TalentNodes.MaxRanks[node]); rank > 0 {
			feral = append(feral, [3]int64{node, 1, rank})
			left -= rank
		}
	}
	if tree.Class != "DRUID" || tree.Tabs[1].Tab != "feral" || left != 0 {
		t.Fatal("synthetic feral talents do not fit the shipped talent table")
	}
	boss := model.Actor{ID: "Creature-0-1-99-1-42-00000001", Name: "Training Colossus", Flags: 0xa48}
	players := make([]model.Actor, 6)
	for i := range players {
		players[i] = model.Actor{ID: "Player-8888-0000CD0" + string(rune('1'+i)), Name: "Partreason" + string(rune('A'+i)) + "-Example", Flags: 0x514}
	}
	druid := players[0]
	nums := func(fields []fixture.Field, values ...int64) []fixture.Field {
		for _, v := range values {
			fields = append(fields, fixture.Number(v))
		}
		return fields
	}
	self := func(id int64, name string) []fixture.Field {
		f := append(fixture.Actor(druid), fixture.Actor(druid)...)
		return append(f, fixture.Number(id), fixture.Text(name), "0x1")
	}
	write(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	write(time.Millisecond, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Synthetic Instance"), fixture.Number(1))
	write(time.Second, "ENCOUNTER_START", fixture.Number(3062), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(10), fixture.Number(99))
	for i, p := range players {
		info := model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)}
		if i == 0 {
			info.Talents = feral
		}
		write(time.Second+time.Millisecond, "COMBATANT_INFO", fixture.Combatant(info)...)
	}
	// Bear from the start (Maul), Dire Bear Form off at 52% of the pull, Cat
	// Form on at 54%, then Shred.
	cast := func(id int64, name string) []fixture.Field {
		f := append(fixture.Actor(druid), fixture.Actor(boss)...)
		f = append(f, fixture.Number(id), fixture.Text(name), "0x1")
		return append(f, fixture.Advanced(model.Event{InfoUnit: druid.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	}
	write(2*time.Second, "SPELL_CAST_SUCCESS", cast(9881, "Maul")...)
	write(time.Second+31200*time.Millisecond, "SPELL_AURA_REMOVED", append(self(9634, "Dire Bear Form"), "BUFF")...)
	write(time.Second+32400*time.Millisecond, "SPELL_AURA_APPLIED", append(self(768, "Cat Form"), "BUFF")...)
	write(time.Second+36*time.Second, "SPELL_CAST_SUCCESS", cast(9830, "Shred")...)
	for i, p := range players {
		hit := append(fixture.Actor(p), fixture.Actor(boss)...)
		hit = append(hit, fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		write(time.Duration(i+3)*time.Second, "SWING_DAMAGE_LANDED", nums(hit, 6000, 6000, -1, 1, 0, 0, 0, 0, 0, 0)...)
	}
	write(61*time.Second, "ENCOUNTER_END", fixture.Number(3062), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(10), fixture.Number(1), fixture.Number(60000))
	write(70*time.Second, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
	return raw.Bytes()
}

// The raid worker's analyze path (engine.go) is the second producer of the
// night file (re-score, upload retry and the worker binary), so it must pass
// result.PartReasonsReady to result.Input.IncludePartReasons, never a fixed
// value. The same all-unclear druid night as the page test carries
// partReasons and noRankCause exactly when the release switch is on
// (key-present == result.PartReasonsReady); hard-wiring true fails it today.
func TestEnginePartReasonsFollowReleaseSwitch(t *testing.T) {
	c := workerAbsorbConfig(t)
	runs, err := Analyze(context.Background(), bytes.NewReader(workerPartReasonsLog(t, c)), c)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs=%d err=%v", len(runs), err)
	}
	night := runs[0].Night.Bytes
	// Guard the fixture: the druid's only output is null and his night is
	// unranked for the output core part (the r3 all-unclear shape).
	var v struct {
		Players map[string]struct {
			Night  map[string]any `json:"night"`
			Fights map[string]struct {
				SpecID string                     `json:"specId"`
				Parts  map[string]json.RawMessage `json:"parts"`
			} `json:"fights"`
		} `json:"players"`
	}
	if err := json.Unmarshal(night, &v); err != nil {
		t.Fatal(err)
	}
	p, ok := v.Players["PartreasonA-Example"]
	if !ok || len(p.Fights) != 1 || p.Night["unrankedReason"] != model.CorePartReason("output") {
		t.Fatalf("fixture: the druid night is not the all-unclear case: %+v", p.Night)
	}
	for _, f := range p.Fights {
		if f.SpecID != "DRUID.feral" || string(f.Parts["output"]) != "null" {
			t.Fatalf("fixture: spec %q output %s", f.SpecID, f.Parts["output"])
		}
	}
	for _, key := range []string{`"partReasons"`, `"noRankCause"`} {
		if got := bytes.Contains(night, []byte(key)); got != result.PartReasonsReady {
			t.Fatalf("night file carries %s=%v, release switch is %v", key, got, result.PartReasonsReady)
		}
	}
}
