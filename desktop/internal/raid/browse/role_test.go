package browse

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestPlayerRoleBossMajority(t *testing.T) {
	for _, tc := range []struct {
		name          string
		bosses, pulls []string
		want          any
	}{
		{"boss majority ignores more trash", []string{"dps", "dps", "tank"}, []string{"tank", "tank", "tank", "tank"}, "dps"},
		{"boss tie is null", []string{"dps", "tank"}, []string{"tank", "tank"}, nil},
		{"no boss rows uses pull majority", nil, []string{"healer", "dps", "healer"}, "healer"},
		{"no boss rows pull tie", nil, []string{"healer", "dps"}, nil},
		{"unknown boss row does not fall back to trash", []string{""}, []string{"tank", "tank"}, nil},
		{"unknown is not a role vote", []string{"", "dps", ""}, []string{"tank"}, "dps"},
		{"three way boss tie", []string{"tank", "dps", "healer"}, nil, nil},
		{"all roles unknown", []string{"", ""}, []string{""}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := sample(t)
			base := in.Result.Fights[0]
			player := base.Players[0]
			in.Result.Fights = nil
			add := func(role string, boss bool) {
				f := base
				f.ID = fmt.Sprintf("%064x", len(in.Result.Fights)+1)
				f.Roles = map[string]string{player.ID: role}
				f.Boss = boss
				if !boss {
					f.ID = fmt.Sprintf("start:%d", len(in.Result.Fights)+1)
				}
				in.Result.Fights = append(in.Result.Fights, f)
			}
			for _, role := range tc.bosses {
				add(role, true)
			}
			if len(tc.bosses) == 0 {
				// A complete boss is needed for a pack, but this player did not attend it.
				other := mt.Player("Support-Two")
				f := base
				f.Players = []model.Actor{other}
				f.Events = []model.Event{{TimeMs: 11000, Kind: model.CastSuccess, Src: other}}
				in.Result.Fights = append(in.Result.Fights, f)
				in.Result.Roster = append(in.Result.Roster, other)
			}
			for _, role := range tc.pulls {
				add(role, false)
			}
			rebind(t, &in)
			before := append([]byte(nil), in.NightFile.Bytes...)
			for _, version := range []int{1, 2} {
				in.FormatVersion = version
				pack, err := Encode(in)
				if err != nil {
					t.Fatal(err)
				}
				row := obj(t, pack.Parts[0].JSON)["players"].([]any)[0].(map[string]any)
				if row["role"] != tc.want {
					t.Fatalf("format %d role = %v, want %v", version, row["role"], tc.want)
				}
				if _, emitted := row["roleVaries"]; emitted {
					t.Fatal("strict site player schema does not accept roleVaries")
				}
				if !bytes.Equal(before, in.NightFile.Bytes) {
					t.Fatal("published per-fight roles changed")
				}
			}
		})
	}
}
