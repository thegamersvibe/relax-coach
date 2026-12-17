package browse

import (
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func activityConfig(t *testing.T) cfg.Config {
	t.Helper()
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

func TestActivityFactIntervalsAndClipping(t *testing.T) {
	in := sample(t)
	f := &in.Result.Fights[0]
	p := f.Players[0]
	pet := mt.Pet("Synthetic Companion", p)
	f.Owners = map[string]string{pet.ID: p.ID}
	f.Events = []model.Event{
		{TimeMs: 11000, Kind: model.CastStart, Src: p, SpellID: 1},
		{TimeMs: 13000, Kind: model.CastSuccess, Src: p, SpellID: 1},
		{TimeMs: 14000, Kind: model.Damage, Src: p, Stream: model.SwingLanded, Amount: model.Some(1)},
		mt.At(15000).Dst(p).Died(0).Build(),
		{TimeMs: 15500, Kind: model.CastSuccess, Src: p}, // dead, but proves life (scoring 1.10.4): +1500
		{TimeMs: 17000, Kind: model.Resurrect, Dst: p},
		{TimeMs: 17000, Kind: model.CastStart, Src: p, SpellID: 2},
		{TimeMs: 17500, Kind: model.CastFailed, Src: p, SpellID: 2},
		{TimeMs: 17000, Kind: model.CastSuccess, Src: pet},                              // pet excluded
		{TimeMs: 17500, Kind: model.Damage, Src: p, SpellID: 75, Amount: model.Some(1)}, // ranged excluded
		{TimeMs: 19000, Kind: model.CastSuccess, Src: p, PowerType: model.Some(3)},
		{TimeMs: 20500, Kind: model.CastSuccess, Src: p}, // retained tail excluded
	}
	for _, version := range []int{1, 2} {
		in.FormatVersion = version
		_, slice := parsedFight(t, in)
		if got := slice["players"].([]any)[0].(map[string]any)["activeMs"]; got != float64(6500) {
			t.Fatalf("format %d activeMs = %v, want 6500", version, got)
		}
	}
}

func TestActivityFactIgnoresScoreEvidence(t *testing.T) {
	for _, value := range []int64{-1, maxSafe + 1, 7000} {
		in := sample(t)
		activity(&in, value)
		_, slice := parsedFight(t, in)
		if got := slice["players"].([]any)[0].(map[string]any)["activeMs"]; got != float64(0) {
			t.Fatalf("score evidence replaced observed zero: %v", got)
		}
	}
}

func TestActivityFactPartialClocks(t *testing.T) {
	for _, known := range []bool{false, true} {
		in := sample(t)
		partial := in.Result.Fights[0]
		partial.ID += ":1"
		partial.Partial = true
		partial.Events = []model.Event{{TimeMs: 11000, Kind: model.CastSuccess, Src: partial.Players[0]}}
		if !known {
			partial.DurationMs = model.Opt{}
		}
		in.Result.Fights = append(in.Result.Fights, partial)
		rebind(t, &in)
		p, err := Encode(in)
		if err != nil {
			t.Fatal(err)
		}
		got := obj(t, p.Parts[2].JSON)["players"].([]any)[0].(map[string]any)["activeMs"]
		if (!known && got != nil) || (known && got != float64(1500)) {
			t.Fatalf("partial known=%v activeMs=%v", known, got)
		}
	}
}

func TestActivityFactRequiresTimingConfig(t *testing.T) {
	for _, field := range []string{"gcd", "energy", "cap"} {
		in := sample(t)
		switch field {
		case "gcd":
			in.Config.Scoring.GCDMs = nil
		case "energy":
			in.Config.Scoring.GCDEnergyMs = nil
		case "cap":
			in.Config.Scoring.ActivityCastCapMs = 0
		}
		got, err := Encode(in)
		if err == nil || !strings.Contains(err.Error(), "activity timing") || !reflect.DeepEqual(got, Pack{}) {
			t.Fatalf("missing %s did not refuse atomically: %v", field, err)
		}
	}
}

func TestActivityWithoutScore(t *testing.T) {
	for _, role := range []string{"tank", ""} {
		t.Run("role="+role, func(t *testing.T) {
			in := sample(t)
			f := &in.Result.Fights[0]
			p := f.Players[0]
			f.InstanceID = 99
			f.Roles = map[string]string{p.ID: role}
			f.Events = append(f.Events, model.Event{TimeMs: 11000, Kind: model.CastSuccess, Src: p})
			in.Result.Scores = score.Score(in.Result.Fights, nil, nil, activityConfig(t))
			fightRows := 0
			for _, n := range in.Result.Scores {
				for _, fs := range n.Fights {
					fightRows++
					for _, part := range fs.Parts {
						if part.Name == "activity" && part.Tenths.Present {
							t.Fatal("fixture unexpectedly has an activity score")
						}
					}
				}
			}
			if (role == "tank" && fightRows != 1) || (role == "" && fightRows != 0) {
				t.Fatalf("fixture fight score rows = %d for role %q", fightRows, role)
			}
			_, slice := parsedFight(t, in)
			got := slice["players"].([]any)[0].(map[string]any)["activeMs"]
			if got != float64(1500) {
				t.Fatalf("unscored participant activeMs = %v, want 1500", got)
			}
		})
	}
}
