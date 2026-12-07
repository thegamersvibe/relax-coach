package result

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestFilteredDeathStillRejectsUnknownConfidence(t *testing.T) {
	in := example()
	outside := model.Actor{ID: "Player-invented-filtered-death", Name: "InventedFilteredDeath-Example"}
	in.Roster = append(in.Roster, outside)
	trash := model.Fight{ID: "trash:1", StartMs: in.Fights[0].EndMs + 1000, EndMs: in.Fights[0].EndMs + 2000, Players: []model.Actor{outside}}
	in.Fights = append(in.Fights, trash)
	in.Deaths = []model.Death{{Player: outside, FightID: trash.ID, TimeMs: trash.StartMs + 1, Cause: model.CauseUnresolved, Confidence: "invented-invalid", OwnerKind: model.OwnerUndecided}}
	if _, err := Encode(in); err == nil || !strings.Contains(err.Error(), "unknown death confidence") {
		t.Fatalf("filtered invalid death accepted: %v", err)
	}
	in.Deaths[0].Confidence = "low"
	if _, err := Encode(in); err != nil {
		t.Fatal("valid filtered death refused", err)
	}
}

func TestDroppedBossSummaryStillValidates(t *testing.T) {
	for _, tc := range []struct {
		name      string
		success   int64
		duplicate bool
		want      string
	}{
		{"non-wipe", 1, false, "summary references non-wipe"},
		{"duplicate", 0, true, "duplicate wipe summary"},
		{"valid-empty-wipe", 0, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := example()
			empty := in.Fights[0]
			empty.ID, empty.Players, empty.Success = "invented-empty-boss", nil, model.Some(tc.success)
			in.Fights = append(in.Fights, empty)
			in.Wipes = []model.Wipe{{FightID: empty.ID, FirstDeath: -1}}
			if tc.duplicate {
				in.Wipes = append(in.Wipes, in.Wipes[0])
			}
			file, err := Encode(in)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("filtered invalid summary accepted: %v", err)
				}
			} else if doc := decodeFile(t, file, err); len(doc["wipes"].([]any)) != 0 {
				t.Fatal("dropped boss wipe was published")
			}
		})
	}
}
