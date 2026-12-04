package result

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestNightFlagsFromCountingFightsOnly(t *testing.T) {
	for _, tc := range []struct {
		name     string
		flags    []string
		score    model.Opt
		partial  bool
		unscored bool
		want     []any
	}{
		{"one-counting-uncalibrated", []string{"uncalibratedSpec"}, model.Some(870), false, false, []any{"uncalibratedSpec"}},
		{"one-counting-build", []string{"differentBuild"}, model.Some(870), false, false, []any{"differentBuild"}},
		{"table-order-and-no-duplicates", []string{"differentBuild", "uncalibratedSpec", "differentBuild", "uncalibratedSpec"}, model.Some(870), false, false, []any{"uncalibratedSpec", "differentBuild"}},
		{"non-counting-only", []string{"differentBuild", "uncalibratedSpec"}, model.Opt{}, false, false, []any{}},
		{"partial-non-counting", []string{"differentBuild", "uncalibratedSpec", "partialFight"}, model.Opt{}, true, false, []any{}},
		{"fight-only-flags", []string{"partialFight", "lowConfidenceFight"}, model.Some(870), false, false, []any{}},
		{"short-counting-fight", []string{"lowConfidenceFight", "uncalibratedSpec"}, model.Some(870), false, false, []any{"uncalibratedSpec"}},
		{"measured-zero-still-counts", []string{"differentBuild"}, model.Some(0), false, false, []any{"differentBuild"}},
		{"night-below-score-threshold", []string{"uncalibratedSpec"}, model.Some(870), false, true, []any{"uncalibratedSpec"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := example()
			first, fs := in.Fights[0], in.Scores[0].Fights[0]
			for i := 1; i < 3; i++ {
				f, s := first, fs
				f.ID = fmt.Sprintf("%064x", i)
				f.StartMs += int64(i) * 120000
				f.EndMs += int64(i) * 120000
				s.FightID = f.ID
				in.Fights = append(in.Fights, f)
				in.Scores[0].Fights = append(in.Scores[0].Fights, s)
			}
			in.Scores[0].Fights[2].Flags = tc.flags
			in.Scores[0].Fights[2].Tenths = tc.score
			in.Fights[2].Partial = tc.partial
			if !tc.score.Present {
				in.Scores[0].Fights[2].Coverage = 0
				in.Scores[0].Fights[2].Parts = nil
			}
			if tc.unscored {
				in.Scores[0].Tenths = model.Opt{}
				in.Scores[0].Coverage = 14
			}
			before, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			file, err := Encode(in)
			v := decodeFile(t, file, err)
			player := obj(obj(v["players"])[in.Roster[0].Name])
			if !reflect.DeepEqual(player["flags"], tc.want) {
				t.Fatalf("night flags=%v want=%v", player["flags"], tc.want)
			}
			if !reflect.DeepEqual(obj(obj(v["players"])[in.Roster[1].Name])["flags"], []any{}) {
				t.Fatal("flags leaked to another player")
			}
			fight := obj(obj(player["fights"])[in.Fights[2].ID])
			if !reflect.DeepEqual(fight["flags"], stringsArray(tc.flags)) {
				t.Fatal("per-fight flags changed", fight["flags"])
			}
			for _, flags := range [][]any{player["flags"].([]any), fight["flags"].([]any)} {
				for _, flag := range flags {
					if flag == "newAt60" {
						t.Fatal("unmeasured newAt60 flag invented")
					}
				}
			}
			// Iterating score rows in another order must not affect flag order or bytes.
			in.Scores[0].Fights[0], in.Scores[0].Fights[2] = in.Scores[0].Fights[2], in.Scores[0].Fights[0]
			again, err := Encode(in)
			if err != nil || !bytes.Equal(file.Bytes, again.Bytes) {
				t.Fatal("flag aggregation is nondeterministic", err)
			}
			in.Scores[0].Fights[0], in.Scores[0].Fights[2] = in.Scores[0].Fights[2], in.Scores[0].Fights[0]
			after, err := json.Marshal(in)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("writer mutated scored input", err)
			}
		})
	}
}
