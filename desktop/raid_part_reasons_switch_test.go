package main

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// partReasonsSwitchLog is one raid kill of encounter 3062 by six players. The
// first is a feral druid (31 talent points in the feral tab) whose form is
// unclear on the pull (13 Dec 3483 shape: bear about 52%, cat about 46%), so
// his output is not applicable on his only pull (N3) and his night is the r3
// all-unclear case. Synthetic names only.
func partReasonsSwitchLog(t *testing.T, c cfg.Config) []byte {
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

// The page builder (pipeline.ResultInput, which also feeds the browse pack)
// is a producer of the night file, so it must pass result.PartReasonsReady to
// result.Input.IncludePartReasons, never a fixed value. Through the real page
// path, the all-unclear druid night carries partReasons and noRankCause
// exactly when the release switch is on. The assertion is key-present ==
// result.PartReasonsReady, so it stays correct when the constant is flipped;
// today (false) hard-wiring true at the call site fails it.
func TestRaidPagePartReasonsFollowReleaseSwitch(t *testing.T) {
	c := absorbSwitchConfig(t)
	pages, err := readRaidPagesChecked(t, partReasonsSwitchLog(t, c), nil, c)
	if err != nil || len(pages) != 1 {
		t.Fatalf("pages=%d err=%v", len(pages), err)
	}
	// Guard the fixture: the druid's night must be the all-unclear case (the
	// page shows the r3 no-rank text), or the absent keys would prove nothing.
	found := false
	for _, rows := range [][]pipeline.PlayerView{pages[0].Ranked, pages[0].Provisional, pages[0].Unscored} {
		for _, row := range rows {
			found = found || row.NoRank == model.NoRankFormUnclear
		}
	}
	if !found {
		t.Fatal("fixture: no player shows the all-unclear no-rank text")
	}
	night := pages[0].NightFile.Bytes
	for _, key := range []string{`"partReasons"`, `"noRankCause"`} {
		if got := bytes.Contains(night, []byte(key)); got != result.PartReasonsReady {
			t.Fatalf("night file carries %s=%v, release switch is %v", key, got, result.PartReasonsReady)
		}
	}
	if !json.Valid(night) {
		t.Fatal("night file is not JSON")
	}
	if result.PartReasonsReady && !bytes.Contains(night, []byte(`"noRankCause":"form_unclear"`)) {
		t.Fatal("switch on but the night file lacks noRankCause form_unclear")
	}
}
