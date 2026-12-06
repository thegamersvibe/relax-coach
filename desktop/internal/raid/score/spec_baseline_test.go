package score_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// A configured profile is not proof that a spec+boss baseline was used.
func TestSpecIdentityWithoutBaselineKeepsUncalibrated(t *testing.T) {
	c := config(t)
	f := fixture("dps", "dps")
	before := score.Score([]model.Fight{f}, nil, nil, c)
	f.Specs = map[string]string{}
	for _, a := range f.Players {
		f.Specs[a.ID] = "WARRIOR.arms"
	}
	got := score.Score([]model.Fight{f}, nil, nil, c)
	for _, n := range got {
		for _, row := range n.Fights {
			if !slices.Contains(row.Flags, "uncalibratedSpec") {
				t.Fatal("missing warning: no spec+boss baseline applied")
			}
		}
	}
	if !reflect.DeepEqual(got, before) {
		t.Fatal("spec identity changed score, parts, night values or flags without a baseline")
	}
}
