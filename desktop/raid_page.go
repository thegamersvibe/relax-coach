package main

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/compare"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Page projection plus separately encoded canonical bytes. Display values never
// become night-file fields or score input.
type raidPageModel struct {
	NightFile                                               result.File
	NoBossNight                                             string // legacy basename, only for page saving and exact sidecar cleanup
	SavedNight                                              string
	LocalPageName, NightFileError                           string
	Parsed                                                  logfmt.ParseReport
	PrepSkipped                                             map[string]int
	Comparison                                              *compare.Report
	ComparisonError                                         string
	OutsideRuns, MissingPulls                               int64
	Deaths                                                  []raidDeathView
	Wipes                                                   []raidWipeView
	Excluded                                                int
	Unmatched                                               []model.PrepReport
	Warnings                                                []string
	Title, Date, Logger, Duration, ConfigVersion, LogStatus string
	NonRaidLabel                                            string
	Dungeon                                                 bool
	Bosses, WipePulls, Kills, Trash, PrepPlayers, Players   int
	Ranked, Provisional, Unscored                           []raidPlayerView
}
type raidPlayerView struct {
	Key                     int
	Name, Role, Score, Rank string
	Coverage                int
	Fights                  []raidFightView
	NightParts              []raidNightPartView
	NightReason             string
	Flags                   []string
}

func raidTenths(v model.Opt, absent string) string {
	if !v.Present {
		return absent
	}
	return fmt.Sprintf("%d.%d", v.V/10, v.V%10)
}
func buildRaidPage(run fights.Run, parsed logfmt.ParseReport, save []byte, c cfg.Config) (raidPageModel, error) {
	return buildRaidPageWithOfficer(run, parsed, save, c, "")
}

func buildRaidPageWithOfficer(run fights.Run, parsed logfmt.ParseReport, save []byte, c cfg.Config, officerPath string) (raidPageModel, error) {
	p := raidPageModel{Parsed: parsed, Title: fmt.Sprintf("Unlisted instance %d", run.InstanceID), Date: time.UnixMilli(run.StartMs).UTC().Format("2 Jan 2006"), Logger: run.Logger.Name, Duration: (time.Duration(run.EndMs-run.StartMs) * time.Millisecond).String(), ConfigVersion: c.Scoring.Version, LogStatus: "complete", Dungeon: run.Kind == model.RunDungeon, Players: len(run.Roster)}
	if run.Kind == model.RunDungeon {
		p.NonRaidLabel = "Dungeon run"
	} else if run.Kind != model.RunRaid {
		p.NonRaidLabel = "Unlisted instance run"
	}
	for _, i := range c.Instances.Instances {
		if i.ID == run.InstanceID {
			p.Title = i.Name
		}
	}
	if run.Partial {
		p.LogStatus = "partial"
	}
	for _, n := range parsed.Skipped {
		if n > 0 {
			p.LogStatus = "incomplete: skipped log lines"
		}
	}
	var deaths []model.Death
	var nightWipes []model.Wipe
	for _, f := range run.Fights {
		if f.Boss {
			p.Bosses++
			if f.Success.Present && f.Success.V == 1 {
				p.Kills++
			}
			if f.Success.Present && f.Success.V == 0 {
				p.WipePulls++
			}
		} else {
			p.Trash++
		}
		ds, wipes, excluded, err := death.Review(f, run.EndMs, c)
		if err != nil {
			return raidPageModel{}, err
		}
		deaths = append(deaths, ds...)
		nightWipes = append(nightWipes, wipes...)
		rows := raidDeathRows(f, ds, c)
		p.Deaths = append(p.Deaths, rows...)
		p.Excluded += excluded
		for _, wipe := range wipes {
			v := raidWipeView{Number: len(p.Wipes) + 1, Fight: f.Name, Duration: "unknown duration"}
			if f.DurationMs.Present {
				v.Duration = (time.Duration(f.DurationMs.V) * time.Millisecond).String()
			}
			if wipe.FirstDeath >= 0 && wipe.FirstDeath < len(rows) {
				v.First = rows[wipe.FirstDeath]
				v.HasFirst = true
			}
			if c.Scoring.Death.SummaryWindowMs != nil {
				v.Window = (time.Duration(*c.Scoring.Death.SummaryWindowMs) * time.Millisecond).String()
			}
			for _, i := range wipe.Following {
				v.Following = append(v.Following, rows[i])
			}
			p.Wipes = append(p.Wipes, v)
		}
	}
	prep, err := raidPrepScores(save, run.Fights, deaths, c)
	if err != nil {
		return raidPageModel{}, err
	}
	if run.Kind != model.RunUnknown {
		// Retain the scorer's publication guard at the application/writer boundary.
		if err := score.Validate(prep.Scores); err != nil {
			return raidPageModel{}, err
		}
		loggers := []string{}
		if run.Logger.Name != "" {
			loggers = append(loggers, run.Logger.Name)
		}
		instance := model.Opt{}
		if run.InstanceID != 0 {
			instance = model.Some(run.InstanceID)
		}
		p.NightFile, err = result.Encode(result.Input{Kind: run.Kind, ConfigVersion: c.Scoring.Version, Build: run.Build, InstanceID: instance, Partial: run.Partial, Fights: run.Fights, Roster: run.Roster, Loggers: loggers, Scores: prep.Scores, Deaths: deaths, Wipes: nightWipes, Source: run.Source,
			InstanceName: run.InstanceName, OffsetH: run.OffsetH,
		})
		if errors.Is(err, result.ErrNoBossFight) {
			p.NoBossNight = raidNoBossNightName(run)
		} else if err != nil {
			// Publication metadata is stricter than local viewing. Keep the
			// scored page, but neither publish nor clean up a night file.
			p.LocalPageName = raidNoBossNightName(run)
			p.NightFileError = "Night file not saved: " + err.Error()
		}
	} else if kind, listed := c.InstanceKind(run.InstanceID, 0); listed && kind == model.RunRaid {
		// A listed raid without an admitted boss stays unknown in 1.9.2.
		// Saving its local notice must not change that admission or its scores.
		complete := false
		for _, f := range run.Fights {
			complete = complete || f.Boss && !f.Partial
		}
		if !complete {
			p.NoBossNight = raidNoBossNightName(run)
		}
	}
	if officerPath != "" {
		report, err := raidComparisonFile(officerPath, prep.Scores, run, c)
		if err != nil {
			p.ComparisonError = err.Error()
		} else {
			p.Comparison = &report
		}
	}
	p.PrepPlayers = len(prep.Matched)
	p.PrepSkipped = prep.Diagnostics.Skipped
	p.Unmatched = prep.Unmatched
	p.Warnings = prep.Diagnostics.Warnings
	byID := map[string]model.NightScore{}
	// Score has already admitted each fight; a non-raid label must not hide
	// eligible trash evidence. Ranking remains governed by the run kind below.
	for _, s := range prep.Scores {
		byID[s.PlayerID] = s
	}
	for i, a := range run.Roster {
		s := byID[a.ID]
		summary, err := score.NightRoleParts(run.Fights, s, c)
		if err != nil {
			return raidPageModel{}, err
		}
		role := summary.Role
		if role == "" {
			role = "see fights"
		}
		if summary.Split {
			role = "split evenly"
		}
		row := raidPlayerView{Key: i, Name: a.Name, Role: role, Score: raidTenths(s.Tenths, "not enough data"), Coverage: s.Coverage}
		row.NightParts, row.NightReason = raidNightParts(summary, c)
		row.Fights, row.Flags = raidPlayerEvidence(s, run.Fights, c)
		if !s.Tenths.Present {
			p.Unscored = append(p.Unscored, row)
		} else if s.Rank.Present && run.Kind == model.RunRaid {
			row.Rank = fmt.Sprint(s.Rank.V)
			p.Ranked = append(p.Ranked, row)
		} else if run.Kind == model.RunDungeon && float64(s.Coverage) >= c.Scoring.Confidence.MinCoverage*100 {
			p.Ranked = append(p.Ranked, row)
		} else {
			p.Provisional = append(p.Provisional, row)
		}
	}
	// The engine owns ranks. Sort by its numeric ranks, not formatted score text.
	sort.SliceStable(p.Ranked, func(i, j int) bool {
		a, b := p.Ranked[i], p.Ranked[j]
		sa, sb := byID[run.Roster[a.Key].ID], byID[run.Roster[b.Key].ID]
		if sa.Rank.V != sb.Rank.V {
			return sa.Rank.V < sb.Rank.V
		}
		return a.Name < b.Name
	})
	return p, nil
}
