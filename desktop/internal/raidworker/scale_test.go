package raidworker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Invented 40-player, three-hour night. cycles controls density, never padding.
// Every source has identical damage; full thirds add casts and landed swings.
func writeScaleNight(t *testing.T, w io.Writer, count, cycles, source int, segment ...bool) {
	t.Helper()
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, event string, fields ...fixture.Field) {
		if err := fixture.Write(w, at.Add(time.Duration(ms)*time.Millisecond), 0, event, fields...); err != nil {
			t.Fatal(err)
		}
	}
	trimmed := len(segment) != 0 && segment[0]
	if !trimmed {
		line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
		line(1, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
	}
	players := make([]model.Actor, 40)
	for i := range players {
		players[i] = model.Actor{ID: fmt.Sprintf("Player-999-%08X", i+1), Name: fmt.Sprintf("Sample%02d-TestRealm", i+1), Flags: 0x512}
	}
	players[0].Flags = 0x511
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	for fight := 0; fight < count; fight++ {
		start := int64(1000 + fight*180000)
		full := source == 3 || fight%3 == source
		line(start, "ENCOUNTER_START", fixture.Number(700001+int64(fight)), fixture.Text("Practice Keeper"), "1", "40", "555")
		for _, p := range players {
			line(start+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
		}
		for cycle := 0; cycle < cycles; cycle++ {
			ms := start + 1000 + int64(cycle)*58000/int64(cycles)
			for i, p := range players {
				fields := append(fixture.Actor(p), fixture.Actor(boss)...)
				fields = append(fields, "900001", fixture.Text("Practice Bolt"), "0x4")
				if full {
					line(ms, "SPELL_CAST_SUCCESS", fields...)
				}
				advanced := append(append([]fixture.Field{}, fields...), fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000 - int64(cycle%1000)), HPMax: model.Some(10000)})...)
				amount := fixture.Number(int64(87 + (cycle+i)%113))
				advanced = append(advanced, amount, amount, "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
				line(ms+1, "SPELL_DAMAGE", advanced...)
				aura := append(append([]fixture.Field{}, fields...), "BUFF")
				line(ms+2, "SPELL_AURA_REFRESH", aura...)
			}
			if full {
				swing := append(fixture.Actor(boss), fixture.Actor(players[0])...)
				swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
				line(ms+3, "SWING_DAMAGE_LANDED", swing...)
			}
		}
		line(start+61000, "ENCOUNTER_END", fixture.Number(700001+int64(fight)), fixture.Text("Practice Keeper"), "1", "40", "1", "60000")
	}
	if !trimmed {
		line(int64(count*180000), "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	}
}

func TestAnalyzeBeyondOldWholeLogEventCap(t *testing.T) {
	var b bytes.Buffer
	writeScaleNight(t, &b, 12, 40, 3)
	got, e := Analyze(context.Background(), bytes.NewReader(b.Bytes()), rules(t))
	if e != nil || len(got) != 1 || got[0].Bosses != 12 {
		t.Fatalf("production-density analysis: runs=%d error=%v", len(got), e)
	}
}

func TestStreamAnalysisMatchesFrozenSmallEngine(t *testing.T) {
	for _, raw := range [][]byte{syntheticLog(t, true, true, false), syntheticLog(t, false, true, true)} {
		want, e := analyzeLegacy(context.Background(), bytes.NewReader(raw), rules(t))
		if e != nil {
			t.Fatal(e)
		}
		got, e := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
		if e != nil {
			t.Fatal(e)
		}
		if !reflect.DeepEqual(withoutListed(got), want) {
			t.Fatal("streamed analysis differs from frozen engine")
		}
	}
	var b bytes.Buffer
	writeScaleNight(t, &b, 6, 3, 3)
	want, e := analyzeLegacy(context.Background(), bytes.NewReader(b.Bytes()), rules(t))
	if e != nil {
		t.Fatal(e)
	}
	got, e := Analyze(context.Background(), bytes.NewReader(b.Bytes()), rules(t))
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(withoutListed(got), want) {
		t.Fatal("40-player analysis differs from frozen engine")
	}
}

// withoutListed drops the one field the frozen engine never had: listed holds
// the configured instance ids for trimNight, not a result of the analysis.
func withoutListed(runs []Analysis) []Analysis {
	out := append([]Analysis(nil), runs...)
	for i := range out {
		out[i].listed = nil
	}
	return out
}
