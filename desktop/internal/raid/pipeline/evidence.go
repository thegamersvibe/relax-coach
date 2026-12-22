package pipeline

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// FightView is one fight of a player's evidence.
type FightView struct {
	Name, Outcome, Duration, Role, Score string
	Coverage                             int
	Flags                                []string
	Parts                                []PartView
}

// PartView is one score part of a fight.
type PartView struct {
	Name, Weight, Score, Against string
	Coverage                     int
	Provisional                  bool
	Evidence                     model.Evidence
	Measures                     []MeasureView
	Preparation                  []string
	OfficerAvoidable             []string `json:",omitempty"`
}

// MeasureView is one measure of a part.
type MeasureView struct{ Name, Score string }

// PlayerEvidence is a player's per-fight evidence and the night's flags.
func PlayerEvidence(n model.NightScore, fights []model.Fight, c cfg.Config) ([]FightView, []string) {
	byID := map[string]model.Fight{}
	for _, f := range fights {
		byID[f.ID] = f
	}
	var out []FightView
	flags := map[string]bool{}
	for _, s := range n.Fights {
		f := byID[s.FightID]
		v := FightView{Name: f.Name, Outcome: "unknown outcome", Duration: "unknown duration", Role: s.Role, Score: Tenths(s.Tenths, "not enough data"), Coverage: s.Coverage, Flags: s.Flags}
		if !f.Boss {
			v.Name = "trash"
			v.Duration = (time.Duration(f.EndMs-f.StartMs) * time.Millisecond).String()
		}
		if f.DurationMs.Present {
			v.Duration = (time.Duration(f.DurationMs.V) * time.Millisecond).String()
		}
		if f.Success.Present {
			if f.Success.V == 1 {
				v.Outcome = "kill"
			} else {
				v.Outcome = "wipe"
			}
		}
		w := c.Scoring.Weights.DPS
		if s.Role == "tank" {
			w = c.Scoring.Weights.Tank
		} else if s.Role == "healer" {
			w = c.Scoring.Weights.Healer
		}
		weights := map[string]float64{"output": w.Output, "activity": w.Activity, "mechanics": w.Mechanics, "utility": w.Utility, "preparation": w.Preparation, "mana": w.Mana}
		for _, part := range s.Parts {
			pv := PartView{Name: part.Name, Weight: strconv.FormatFloat(weights[part.Name], 'f', -1, 64) + "%", Score: Tenths(part.Tenths, "not measured"), Coverage: part.Coverage, Provisional: part.Provisional, Evidence: part.Evidence}
			if part.NotBuilt {
				// D14b's state words (COMPILED D30b): dropped because it
				// would have lowered the score, or no data.
				pv.Score, pv.Weight = "not measured", "excluded"
				if part.Evidence.Counts["utility_not_counted.lowered"] == 1 {
					pv.Score = "not counted"
				}
			}
			if part.OutputNotApplicable() {
				pv.Score, pv.Weight = model.OutputFormUnclear, "excluded"
			}
			if part.Name == "mechanics" {
				pv.OfficerAvoidable = score.OfficerAvoidableExplanations(f.EncounterID, part.Evidence.Counts, c)
			}
			if part.Name == "preparation" {
				for _, category := range []string{"potion", "food", "flask", "elixir"} {
					if count, ok := part.Evidence.Counts[category+"_count"]; ok {
						pv.Preparation = append(pv.Preparation, "Reported stock by category: "+category+" "+strconv.FormatInt(count, 10)+" (maximum reported before this fight)")
					}
				}
				if slots, ok := part.Evidence.Counts["better_gear_slots"]; ok {
					pv.Preparation = append(pv.Preparation, "Better item in bags: "+strconv.FormatInt(slots, 10)+" reported scored slots")
				}
			}
			switch part.Baseline {
			case "role":
				pv.Against = "role median, this fight"
			case "own":
				pv.Against = "own report / counts"
			case "guild":
				pv.Against = "guild"
			default:
				pv.Against = "no baseline"
			}
			names := []string{}
			for key := range part.Evidence.Counts {
				if strings.HasPrefix(key, "measured.") {
					names = append(names, strings.TrimPrefix(key, "measured."))
				}
			}
			sort.Strings(names)
			for _, name := range names {
				value, present := part.Evidence.Counts["points_tenths."+name]
				measured := part.Evidence.Counts["measured."+name] == 1
				pv.Measures = append(pv.Measures, MeasureView{Name: name, Score: Tenths(model.Opt{V: value, Present: measured && present}, "not measured")})
			}
			v.Parts = append(v.Parts, pv)
		}
		for _, flag := range s.Flags {
			flags[flag] = true
		}
		out = append(out, v)
	}
	all := []string{}
	for flag := range flags {
		all = append(all, flag)
	}
	sort.Strings(all)
	return out, all
}
