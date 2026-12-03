package result

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestPhaseOneDeathEvidenceShape(t *testing.T) {
	for _, count := range []int{0, 20, 21} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			in := example()
			fight := in.Fights[0]
			times := make([]int64, count)
			relative := make([]any, count)
			for i := range times {
				times[i] = fight.StartMs + int64(i)
				relative[i] = float64(i)
			}
			in.Deaths = []model.Death{{Player: in.Roster[0], FightID: fight.ID, TimeMs: fight.StartMs + 100, Cause: model.CauseUnresolved, Confidence: "low", OwnerKind: model.OwnerUndecided, Evidence: times}}
			file, err := Encode(in)
			if count > 20 {
				if err == nil || file.Bytes != nil {
					t.Fatal("oversized death evidence published")
				}
				return
			}
			v := decodeFile(t, file, err)
			player := obj(obj(v["players"])[in.Roster[0].Name])
			death := obj(player["deaths"].([]any)[0])
			want := map[string]any{"text": nil, "counts": map[string]any{}, "atMs": relative}
			if !reflect.DeepEqual(death["evidence"], want) {
				t.Fatalf("death evidence=%#v want=%#v", death["evidence"], want)
			}
			// Death's nullable text does not relax the part-evidence contract.
			part := obj(obj(obj(obj(player["fights"])[fight.ID])["parts"])["mechanics"])
			if !reflect.DeepEqual(part["evidence"], map[string]any{"text": "One owned death was observed.", "counts": map[string]any{"owned_deaths": float64(1)}, "atMs": []any{float64(100)}}) {
				t.Fatal("part evidence changed", part["evidence"])
			}
			again, err := Encode(in)
			if err != nil || !bytes.Equal(file.Bytes, again.Bytes) {
				t.Fatal("death projection changed between encodes", err)
			}
			in.Scores[0].Fights[0].Parts[0].Evidence.Text = ""
			if _, err := Encode(in); err == nil {
				t.Fatal("part evidence still requires text")
			}
		})
	}
}
