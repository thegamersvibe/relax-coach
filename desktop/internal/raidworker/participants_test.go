package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestWorkerDropsOutsiderOnlyBosses(t *testing.T) {
	assertPublishedCoverageCount(t)
	for _, allOutside := range []bool{false, true} {
		var raw strings.Builder
		boss := 0
		for _, line := range strings.SplitAfter(string(syntheticLog(t, true, true)), "\n") {
			if strings.Contains(line, "ENCOUNTER_START,") {
				boss++
			}
			if allOutside || boss == 2 {
				if strings.Contains(line, "COMBATANT_INFO,") {
					continue
				}
				line = strings.ReplaceAll(line, "0x511", "0x518")
				// Use a genuinely unproved player, not the first boss's member
				// with only its local affiliation flags removed.
				line = strings.ReplaceAll(line, "Player-999-FA001ABC", "Player-999-FA002ABC")
				line = strings.ReplaceAll(line, "SampleA-TestRealm", "InventedWorkerVisitor-Example")
			}
			raw.WriteString(line)
		}
		analyses, err := Analyze(context.Background(), bytes.NewReader([]byte(raw.String())), rules(t))
		if err != nil {
			t.Fatal(err)
		}
		if allOutside {
			if len(analyses) != 0 {
				t.Fatal("outsiders-only night published")
			}
			continue
		}
		if len(analyses) != 1 {
			t.Fatalf("analyses=%d", len(analyses))
		}
		a := analyses[0]
		var doc struct {
			NightID string
			Players map[string]json.RawMessage
			Fights  []json.RawMessage
		}
		if err := json.Unmarshal(a.Night.Bytes, &doc); err != nil {
			t.Fatal(err)
		}
		if a.Bosses != 1 || len(a.spans) != 1 || len(doc.Fights) != 1 || a.NightID != doc.NightID || a.CoverageCount != int64(len(doc.Players)) {
			t.Fatal("worker metadata includes dropped boss or differs from published night")
		}
	}
}
