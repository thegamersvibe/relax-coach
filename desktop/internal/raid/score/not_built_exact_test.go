package score

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"math/big"
	"testing"
)

func TestNotBuiltExactMaxima(t *testing.T) {
	loaded, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	c := loaded.Snapshot()
	for _, tc := range []struct {
		role                        string
		output, activity, mechanics int64
		before, after               string
	}{
		{"dps", 100, 100, 70, "74", "740/9"},
		{"healer", 100, 100, 70, "64", "80"},
		{"healer", 50, 100, 70, "103/2", "515/8"},
		{"tank", 100, 100, 50, "95/2", "190/3"},
		{"tank", 0, 0, 50, "35/2", "70/3"},
	} {
		for _, excluded := range []bool{false, true} {
			parts := []partResult{}
			for _, x := range []struct {
				name string
				cov  int64
			}{{"output", tc.output}, {"activity", tc.activity}, {"mechanics", tc.mechanics}, {"utility", 0}, {"preparation", 0}} {
				p := partResult{Part: model.Part{Name: x.name, NotBuilt: excluded && x.name == "utility"}, coverage: integer(x.cov)}
				if x.cov > 0 {
					p.Tenths = model.Some(700)
				}
				parts = append(parts, p)
			}
			_, _, actual := combine(parts, partWeights(tc.role, c), c)
			expected := tc.before
			if excluded {
				expected = tc.after
			}
			want, _ := new(big.Rat).SetString(expected)
			if actual.Cmp(want) != 0 {
				t.Fatalf("role=%s excluded=%v got=%s want=%s", tc.role, excluded, actual, want)
			}
		}
	}
}
