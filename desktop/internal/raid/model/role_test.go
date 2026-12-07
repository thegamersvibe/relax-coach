package model_test

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

func TestRoleMajorityBossPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name          string
		bosses, pulls []string
		want          string
	}{
		{"boss majority", []string{"dps", "tank", "dps"}, []string{"tank", "tank", "tank"}, "dps"},
		{"boss tie", []string{"tank", "dps"}, []string{"tank", "tank"}, ""},
		{"unknown boss prevents fallback", []string{""}, []string{"tank"}, ""},
		{"unknown not a vote", []string{"", "", "dps"}, nil, "dps"},
		{"no boss majority", nil, []string{"dps", "dps", "tank"}, "dps"},
		{"no boss tie", nil, []string{"tank", "dps"}, ""},
		{"no boss single tank", nil, []string{"tank"}, "tank"},
		{"empty", nil, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var v model.RoleMajority
			for _, r := range tc.pulls {
				v.Add(false, r)
			}
			for _, r := range tc.bosses {
				v.Add(true, r)
			}
			if got := v.Role(); got != tc.want {
				t.Fatalf("role=%q want %q", got, tc.want)
			}
		})
	}
}
