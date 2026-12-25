package score_test

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"reflect"
	"slices"
	"testing"
)

// A kill with every subset of three non-kill types, in either order.
func TestA09KillsGenerated(t *testing.T) {
	t.Parallel()
	c := killsOnlyConfig(t)
	for _, role := range []string{"tank", "dps", "healer"} {
		kill := fixture(role, role, "dps", "dps")
		kill.ID = "kill"
		only := []model.Fight{kill}
		ref := score.Score(only, nil, nil, c)
		if len(ref) != len(kill.Players) {
			t.Fatal("empty roster")
		}
		for mask := 0; mask < 16; mask++ {
			fs := slices.Clone(only)
			for j := 0; j < 3; j++ {
				if mask&(1<<j) != 0 {
					f := kill
					f.ID = fmt.Sprint(j)
					f.Success = model.Some(0)
					if j == 1 {
						f.Boss = false
					}
					if j == 2 {
						f.Success = model.Opt{}
					}
					fs = append(fs, f)
				}
			}
			if mask&8 != 0 {
				slices.Reverse(fs)
			}
			got := score.Score(fs, nil, nil, c)
			if len(got) != len(ref) {
				t.Fatal(mask, len(got))
			}
			for i, n := range got {
				r := ref[i]
				if n.PlayerID != r.PlayerID || n.Tenths != r.Tenths || n.Coverage != r.Coverage || n.Rank != r.Rank || n.UnrankedReason != r.UnrankedReason || !slices.Equal(n.ExcludedParts(), r.ExcludedParts()) || n.OutputFormUnclearOnEveryPull() != r.OutputFormUnclearOnEveryPull() {
					t.Fatalf("%s %d player %d totals differ", role, mask, i)
				}
				a, err := score.NightRoleParts(model.RunRaid, fs, n, c)
				if err != nil {
					t.Fatal(err)
				}
				b, err := score.NightRoleParts(model.RunRaid, only, r, c)
				if err != nil {
					t.Fatal(err)
				}
				x, _ := pipeline.NightParts(a, c)
				y, _ := pipeline.NightParts(b, c)
				if !reflect.DeepEqual(x, y) || !reflect.DeepEqual(a, b) {
					t.Fatalf("%s %d player %d: %+v vs %+v", role, mask, i, x, y)
				}
				w, _ := score.NightContributing(model.RunRaid, fs, n, a.Role, c)
				for id := range w {
					if id != kill.ID {
						t.Fatal(id)
					}
				}
			}
		}
	}
}
