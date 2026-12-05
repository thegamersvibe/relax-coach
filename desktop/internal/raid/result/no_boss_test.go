package result_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

func TestEncodeRequiresCompleteBossFight(t *testing.T) {
	complete := model.Fight{ID: "complete", Boss: true, EncounterID: 42, StartMs: 1000, EndMs: 61000, DurationMs: model.Some(60000), Success: model.Some(1)}
	complete.Players = []model.Actor{{ID: "Player-fixture-member", Name: "InventedMember-Example"}}
	wipe := complete
	wipe.Success = model.Some(0)
	partial := complete
	partial.ID, partial.Partial = "partial", true
	pull := complete
	pull.ID, pull.Boss = "pull", false
	for _, kind := range []model.RunKind{model.RunRaid, model.RunDungeon} {
		for _, tc := range []struct {
			name   string
			fights []model.Fight
			want   bool
		}{
			{"empty", nil, false},
			{"trash_only", []model.Fight{pull}, false},
			{"partial_boss_only", []model.Fight{partial}, false},
			{"trash_and_partial_boss", []model.Fight{pull, partial}, false},
			{"one_complete_kill", []model.Fight{complete}, true},
			{"one_complete_wipe", []model.Fight{wipe}, true},
			{"complete_with_trash_and_partial", []model.Fight{pull, partial, complete}, true},
		} {
			t.Run(fmt.Sprintf("kind_%d/%s", kind, tc.name), func(t *testing.T) {
				file, err := result.Encode(result.Input{Kind: kind, ConfigVersion: "1.5.0", InstanceID: model.Some(99), Partial: true, Fights: tc.fights})
				if tc.want {
					if err != nil || file.Name == "" || len(file.Bytes) == 0 {
						t.Fatalf("complete boss refused: file=%q, err=%v", file.Name, err)
					}
					return
				}
				if !errors.Is(err, result.ErrNoBossFight) {
					t.Fatalf("no complete boss: got file %q (%d bytes), err=%v; want ErrNoBossFight", file.Name, len(file.Bytes), err)
				}
				if file.Name != "" || file.Bytes != nil {
					t.Fatalf("refusal returned a file: %q (%d bytes)", file.Name, len(file.Bytes))
				}
			})
		}
	}
}
