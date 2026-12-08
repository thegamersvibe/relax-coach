package score_test

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// The shipped uncalibrated profiles were gearing styles, not specs, and were
// removed (owner ruling), so no shipped profile is uncalibrated now. The flag
// stays in specs.json; this test sets it on a shipped profile in memory.
const uncalibratedSpec = "PALADIN.holy"

func setUncalibrated(t *testing.T, c *cfg.Config, value bool) {
	t.Helper()
	for i := range c.Specs.Profiles {
		if c.Specs.Profiles[i].ID == uncalibratedSpec {
			c.Specs.Profiles[i].Uncalibrated = value
			return
		}
	}
	t.Fatalf("no shipped %s profile", uncalibratedSpec)
}

func TestUncalibratedOutputExcluded(t *testing.T) {
	c := config(t)
	if profile, ok := c.Profile(uncalibratedSpec); !ok || profile.Uncalibrated {
		t.Fatalf("shipped %s must exist and be calibrated", uncalibratedSpec)
	}
	setUncalibrated(t, &c, true)
	if profile, _ := c.Profile(uncalibratedSpec); !profile.Uncalibrated {
		t.Fatal("in-memory flag not seen by Profile")
	}
	for _, role := range []string{"dps", "tank", "healer"} {
		t.Run(role, func(t *testing.T) {
			f := fixture(role, role, role)
			a := f.Players[0]
			f.Specs = map[string]string{a.ID: uncalibratedSpec}
			ns := score.Score([]model.Fight{f}, nil, nil, c)
			n := playerScore(t, ns, a)
			p := part(t, n, "output")
			if p.Tenths.Present || p.Coverage != 0 || p.Baseline != "" || p.Provisional || n.Rank.Present {
				t.Fatalf("uncalibrated output measured/ranked: %+v", n)
			}
			if !slices.Contains(n.Fights[0].Flags, "uncalibratedSpec") || !part(t, n, "activity").Tenths.Present || !part(t, n, "mechanics").Tenths.Present {
				t.Fatal("flag missing or other parts excluded")
			}
			peer := part(t, playerScore(t, ns, f.Players[1]), "output")
			if !peer.Tenths.Present || peer.Evidence.Counts["baseline_players"] != 2 {
				t.Fatalf("unknown peers must retain role fallback without uncalibrated peer: %+v", peer)
			}
		})
	}
	f := fixture("dps", "dps")
	f.Specs = map[string]string{f.Players[0].ID: uncalibratedSpec}
	setUncalibrated(t, &c, false)
	n := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), f.Players[0])
	// Profile eligibility admits output; only an applied spec baseline clears the warning.
	if !part(t, n, "output").Tenths.Present || !slices.Contains(n.Fights[0].Flags, "uncalibratedSpec") {
		t.Fatal("calibrated profile was excluded by name rather than flag")
	}
}
