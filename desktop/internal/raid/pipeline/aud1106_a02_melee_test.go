package pipeline

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

// The melee-only unit must not displace the damage target even if it
// takes cleave and has the largest observed health pool.
func TestA02MeleeOnlyNeverWinsFallback(t *testing.T) {
	type row struct {
		Fights map[string]struct {
			Role  string
			Score *float64
			Parts map[string]*struct {
				Score    *float64
				Evidence struct{ Counts map[string]int64 }
			}
		}
		Night struct {
			Score    *float64
			Rank     *int
			Coverage float64
		}
	}
	read := func(raw []byte) map[string]row {
		t.Helper()
		nights, err := Build(bytes.NewReader(raw), nil, testConfig(t), Options{Engine: "test", PackFormats: []int{}})
		if err != nil || len(nights) != 1 || nights[0].Status != StatusPublished {
			t.Fatalf("publish: %d nights, %v", len(nights), err)
		}
		var n struct{ Players map[string]row }
		if err := json.Unmarshal(nights[0].File.Bytes, &n); err != nil {
			t.Fatal(err)
		}
		return n.Players
	}
	// Move one shot to the melee unit. Vary only the caster's health.
	lines := bytes.Split(barrowMeleeLog(t), []byte("\n"))
	for i, line := range lines {
		if bytes.Contains(line, []byte("SPELL_DAMAGE,")) && bytes.Contains(line, []byte(barrowDps.ID)) {
			line = bytes.ReplaceAll(line, []byte("259902-00000001"), []byte("271308-00000002"))
			line = bytes.ReplaceAll(line, []byte("Synthetic Spinner"), []byte("Synthetic Claw"))
			lines[i] = bytes.ReplaceAll(line, []byte(",4000000,5000000,"), []byte(",900000,1000000,"))
			break
		}
	}
	raw := bytes.Join(lines, []byte("\n"))
	control := read(raw)
	small := read(bytes.ReplaceAll(raw, []byte(",4000000,5000000,"), []byte(",400000,500000,")))
	dps := control[barrowDps.Name]
	if len(dps.Fights) != 1 || dps.Night.Rank == nil || dps.Night.Score == nil {
		t.Fatal("expected one ranked control fight")
	}
	for id, f := range dps.Fights {
		out := f.Parts["output"]
		if f.Score == nil || out == nil || out.Evidence.Counts["boss_damage"] != 19*200 || control[barrowTank.Name].Fights[id].Role != "tank" {
			t.Fatal("control needs caster damage and a melee tank")
		}
	}
	if !reflect.DeepEqual(control, small) {
		t.Error("changing caster HP changed roles, part evidence, fight score or night score/coverage/rank")
	}
}
