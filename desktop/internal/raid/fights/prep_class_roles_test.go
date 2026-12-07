package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// prepClassFor answers Params.PrepClassFor with one class for bram, after
// checking the run it is asked about is final: every fight has its detail.
func prepClassFor(t *testing.T, class string, asked *int) func(Run) func(string) string {
	return func(r Run) func(string) string {
		*asked++
		if len(r.Fights) == 0 || len(r.Details) != len(r.Fights) {
			t.Errorf("PrepClassFor asked about %d fights with %d details", len(r.Fights), len(r.Details))
		}
		return func(name string) string {
			if name == bram.Name {
				return class
			}
			return ""
		}
	}
}

// Raid run, unknown specs, bram takes 37.5% of boss A's melee damage. The
// run's prep class is resolved before the tank class gate settles roles, on
// Build, Read and Stream alike: prep WARRIOR with no class cast is a tank,
// prep MAGE beside a warrior cast is dps (the prep class wins over the cast,
// as ResolveClasses publishes it). The published class is that same class.
func TestPrepClassForDecidesShareTank(t *testing.T) {
	for _, tc := range []struct {
		name, prep, want string
		spell            int64
	}{
		{"prep warrior, no cast", "WARRIOR", "tank", 0},
		{"prep mage, warrior cast", "MAGE", "dps", 1},
	} {
		for _, mode := range []string{"Build", "Read", "Stream"} {
			asked := 0
			p := measuredKindParams()
			p.PrepClassFor = prepClassFor(t, tc.prep, &asked)
			_, got := measuredKindRun(t, measuredKindEvents(43, 43, 10, tc.spell), p, mode)
			if got[0][bram.ID] != tc.want || got[0][alia.ID] != "tank" {
				t.Errorf("%s/%s: boss roles %v, want bram %q beside the warrior tank", tc.name, mode, got[0], tc.want)
			}
			if asked == 0 {
				t.Errorf("%s/%s: PrepClassFor never asked", tc.name, mode)
			}
		}
		p := measuredKindParams()
		asked := 0
		p.PrepClassFor = prepClassFor(t, tc.prep, &asked)
		r, err := Build(measuredKindEvents(43, 43, 10, tc.spell), p)
		if err != nil {
			t.Fatal(err)
		}
		for i, f := range only(t, r).Fights {
			if f.Classes[bram.ID] != tc.prep {
				t.Errorf("%s: fight %d published class %q, want %q", tc.name, i, f.Classes[bram.ID], tc.prep)
			}
		}
	}
}

// The compact night vote (index mode, no detailed fight) sees the same prep
// class: a prep warrior with no cast who takes 37.5% of the only boss's melee
// votes tank; a prep mage with a warrior cast votes dps.
func TestPrepClassForDecidesNightVote(t *testing.T) {
	for _, tc := range []struct {
		name, prep, want string
		spell            int64
	}{
		{"prep warrior, no cast", "WARRIOR", "tank", 0},
		{"prep mage, warrior cast", "MAGE", "dps", 1},
	} {
		var bossOnly []model.Event
		for _, e := range measuredKindEvents(43, 43, 10, tc.spell) {
			if e.TimeMs < 100000 {
				bossOnly = append(bossOnly, e)
			}
		}
		asked := 0
		p := measuredKindParams()
		p.DetailsFor = nil
		p.PrepClassFor = prepClassFor(t, tc.prep, &asked)
		r, err := Build(bossOnly, p)
		if err != nil {
			t.Fatal(err)
		}
		if got := only(t, r).nightRoles[bram.ID]; got != tc.want {
			t.Errorf("%s: night role %q, want %q", tc.name, got, tc.want)
		}
	}
}
