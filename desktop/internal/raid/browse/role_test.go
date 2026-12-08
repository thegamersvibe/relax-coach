package browse

import (
	"bytes"
	"encoding/json"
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
				rows := obj(t, pack.Parts[0].JSON)["players"].([]any)
				row := rows[0].(map[string]any)
				if len(tc.bosses) == 0 {
					// A raid night roster holds only boss participants: the
					// boss-less player is no pack player at all.
					if len(rows) != 1 || row["name"] != "Support-Two" {
						t.Fatalf("format %d published a player without boss rows", version)
					}
				} else if row["role"] != tc.want {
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

// The no-boss fallback of majorityRole stays reachable only through a
// published night whose player has no boss rows; pin it directly.
func TestMajorityRoleNoBossFallback(t *testing.T) {
	fights := []publishedFight{{ID: "boss", Type: "boss"}, {ID: "t1", Type: "trash"}, {ID: "t2", Type: "trash"}, {ID: "t3", Type: "trash"}}
	for _, tc := range []struct {
		rows string
		want any
	}{
		{`{"t1":{"Role":"healer"},"t2":{"Role":"dps"},"t3":{"Role":"healer"}}`, "healer"},
		{`{"t1":{"Role":"healer"},"t2":{"Role":"dps"}}`, nil},
		{`{"boss":{"Role":null},"t1":{"Role":"tank"}}`, nil},
	} {
		var p publishedPlayer
		if err := json.Unmarshal([]byte(`{"Fights":`+tc.rows+`}`), &p); err != nil {
			t.Fatal(err)
		}
		if got := majorityRole(p, fights); got != tc.want {
			t.Fatalf("%s: role = %v, want %v", tc.rows, got, tc.want)
		}
	}
}
