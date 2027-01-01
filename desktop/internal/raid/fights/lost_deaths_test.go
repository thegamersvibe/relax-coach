package fights

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A death line no pull read is lost when it is stamped inside a pull of the
// run it was read in, and counts once even where two pulls touch.
func TestLostDeaths(t *testing.T) {
	pulls := []model.Fight{{StartMs: 1000, EndMs: 2000}, {StartMs: 2000, EndMs: 3000}}
	for _, x := range []struct {
		name  string
		death playerDeathPosition
		want  []int
	}{
		{"before", playerDeathPosition{at: 999}, []int{0, 0}},
		{"at the start", playerDeathPosition{at: 1000}, []int{1, 0}},
		{"in two pulls", playerDeathPosition{at: 2000}, []int{1, 0}},
		{"at the end", playerDeathPosition{at: 3000}, []int{1, 0}},
		{"after", playerDeathPosition{at: 3001}, []int{0, 0}},
		{"read by a pull", playerDeathPosition{at: 1500, inFight: true}, []int{0, 0}},
		{"in a run without a pull", playerDeathPosition{at: 1500, run: 1}, []int{0, 0}},
		{"in the run after it", playerDeathPosition{at: 1500, run: 2}, []int{0, 1}},
		{"after the last run", playerDeathPosition{at: 1500, run: 3}, []int{0, 0}},
	} {
		t.Run(x.name, func(t *testing.T) {
			r := Result{Runs: []Run{{Fights: pulls, EndMs: 9000}, {Fights: pulls, EndMs: 9000}}}
			r.countPlayerDeaths([]playerDeathPosition{x.death}, []int{0, -1, 1})
			if got := []int{r.Runs[0].LostDeaths, r.Runs[1].LostDeaths}; !slices.Equal(got, x.want) {
				t.Errorf("lost %v, want %v", got, x.want)
			}
		})
	}
}
