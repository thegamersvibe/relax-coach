package main

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/compare"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Page projection plus separately encoded canonical bytes. Display values never
// become night-file fields or score input.
type raidPageModel struct {
	BrowsePacks                                             []upload.PackInput `json:"-"`
	BrowseError                                             string
	NightFile                                               result.File
	NoBossNight                                             string // legacy basename, only for page saving and exact sidecar cleanup
	SavedNight, SavedPage, SaveError                        string
	LocalPageName, NightFileError                           string
	Parsed                                                  logfmt.ParseReport
	PrepSkipped                                             map[string]int
	Comparison                                              *compare.Report
	ComparisonError                                         string
	OutsideRuns, MissingPulls                               int64
	ClassAmbiguousPlayers, ClassDisagreements               int
	TalentRejectedSnapshots                                 int
	Deaths                                                  []raidDeathView
	Wipes                                                   []raidWipeView
	Excluded                                                int
	Unmatched                                               []model.PrepReport
	Warnings                                                []string
	Title, Date, Logger, Duration, ConfigVersion, LogStatus string
	RulesRefused                                            string `json:",omitempty"` // set only after a refused rules download
	NonRaidLabel                                            string
	Dungeon                                                 bool
	Bosses, WipePulls, Kills, Trash, PrepPlayers, Players   int
	Ranked, Provisional, Unscored                           []raidPlayerView
}
type raidPlayerView struct {
	Key                           int
	Name, Role, Score, Rank       string
	Coverage                      int
	Fights                        []raidFightView
	NightParts                    []raidNightPartView
	NightReason                   string
	ExcludedParts, UnrankedReason string
	Flags                         []string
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
	b := newRaidPageBuilder(run, func(i int) (int8, bool) {
		if len(run.Fights[i].Events) == 0 {
			return 0, false
		}
		return run.Fights[i].Events[0].OffsetH, true
	}, save, c)
	for _, f := range run.Fights {
		if err := b.fight(f, run.EndMs); err != nil {
			return raidPageModel{}, err
		}
	}
	return b.page(run, parsed, officerPath)
}

// raidPageBuilder builds one run's page a fight at a time, so a streamed read
// can drop each fight's events once its deaths and scores are taken. It is
// seeded with the run's final fight metadata; fight must then see each fight
// with its events in run order, and page takes the run's final Result.
type raidPageBuilder struct {
	pack           *raidPackCapture
	p              raidPageModel
	c              cfg.Config
	kind           model.RunKind
	prep           raidPrepResult
	prepErr        error // reported by page, after every fight's deaths, as before
	classCasts     map[string][]string
	identityParams fights.Params
	night          *score.Night
	offsetH        func(int) (int8, bool)
	// The night file needs every fight's deaths and wipes for the whole run.
	deaths     []model.Death
	nightWipes []model.Wipe
}

func newRaidPageBuilder(run fights.Run, offsetH func(int) (int8, bool), save []byte, c cfg.Config) *raidPageBuilder {
	b := &raidPageBuilder{c: c, kind: run.Kind, offsetH: offsetH}
	b.prep, b.prepErr = raidPrep(save, run.Fights, offsetH)
	b.classCasts = run.ClassCasts
	b.identityParams = raidFightParams(c)
	b.identityParams.PrepClass = raidPrepClass(b.prep.Matched, c)
	if b.prepErr == nil {
		b.night = score.NewNight(run.Kind, run.Fights, b.prep.Reports, c)
		b.night.IncludeAbsorbEvidence(score.AbsorbsReaderReady)
	}
	return b
}

func (b *raidPageBuilder) fight(f model.Fight, runEndMs int64) error {
	fights.ResolveClasses(&f, b.classCasts, b.identityParams)
	p, c := &b.p, b.c
	if b.kind == model.RunRaid && len(f.Players) == 0 {
		return nil
	}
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
	ds, wipes, excluded, err := death.Review(f, runEndMs, c)
	if err != nil {
		return err
	}
	b.deaths = append(b.deaths, ds...)
	b.nightWipes = append(b.nightWipes, wipes...)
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
	if b.night != nil {
		// Scoring counts only deaths carrying this fight's ID.
		b.night.Fight(f, ds)
	}
	b.pack.add(f)
	return nil
}

func (b *raidPageBuilder) page(run fights.Run, parsed logfmt.ParseReport, officerPath string) (raidPageModel, error) {
	if b.prepErr != nil {
		return raidPageModel{}, b.prepErr
	}
	c, p := b.c, b.p
	run.Fights = append([]model.Fight(nil), run.Fights...)
	p.ClassAmbiguousPlayers = run.ClassAmbiguousPlayers
	p.TalentRejectedSnapshots = run.TalentRejectedSnapshots
	p.ClassDisagreements = fights.ResolveRunClasses(run.Fights, b.classCasts, b.identityParams)
	p.Parsed, p.Title, p.Date, p.Logger = parsed, fmt.Sprintf("Unlisted instance %d", run.InstanceID), time.UnixMilli(run.StartMs).UTC().Format("2 Jan 2006"), run.Logger.Name
	p.Duration, p.ConfigVersion, p.LogStatus = (time.Duration(run.EndMs-run.StartMs) * time.Millisecond).String(), c.ConfigVersion(), "complete"
	p.RulesRefused = rulesRefusedLine(startupRulesStatus, c.RulesSource())
	p.RulesRefused = pageRulesLine(p.RulesRefused)
	roster := (result.Input{Kind: run.Kind, Fights: run.Fights, Roster: run.Roster}).NightRoster()
	p.Dungeon, p.Players = run.Kind == model.RunDungeon, len(roster)
	if run.Kind == model.RunRaid {
		names := map[string]bool{}
		for _, a := range roster {
			names[a.Name] = true
		}
		p.Deaths = nil
		for _, d := range b.p.Deaths {
			if names[d.Player] {
				p.Deaths = append(p.Deaths, d)
			}
		}
	}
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
	prep := b.prep
	prep.Scores = b.night.Result()
	var err error
	if run.Kind != model.RunUnknown {
		// Retain the scorer's publication guard at the application/writer boundary.
		if err := score.Validate(prep.Scores); err != nil {
			return raidPageModel{}, err
		}
		p.NightFile, err = result.Encode(b.resultInput(run))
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
	b.buildPacks(&p, run)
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
	for i, a := range roster {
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
		row.ExcludedParts, row.UnrankedReason = strings.Join(s.ExcludedParts(), ", "), s.UnrankedReason
		// Only a raid ranks; a dungeon or unlisted run has no "Unranked" line.
		if run.Kind != model.RunRaid {
			row.UnrankedReason = ""
		}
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
		sa, sb := byID[roster[a.Key].ID], byID[roster[b.Key].ID]
		if sa.Rank.V != sb.Rank.V {
			return sa.Rank.V < sb.Rank.V
		}
		return a.Name < b.Name
	})
	return p, nil
}

func (b *raidPageBuilder) resultInput(run fights.Run) result.Input {
	loggers := []string{}
	if run.Logger.Name != "" {
		loggers = append(loggers, run.Logger.Name)
	}
	instance := model.Opt{}
	if run.InstanceID != 0 {
		instance = model.Some(run.InstanceID)
	}
	return result.Input{IncludeSpecs: result.SpecsReaderReady, IncludeCoverageDetail: result.CoverageDetailReady, Kind: run.Kind, ConfigVersion: b.c.ConfigVersion(), Build: run.Build, InstanceID: instance, Partial: run.Partial, Fights: b.encodeFights(run.Fights), Roster: run.Roster, Loggers: loggers, Scores: b.night.Result(), Deaths: b.deaths, Wipes: b.nightWipes, Source: run.Source, InstanceName: run.InstanceName, OffsetH: run.OffsetH}
}

// encodeFights gives each fight its own clock offset for the night file. A
// streamed run drops fight events, and the encoder reads a fight's offset from
// its first event, so a one-event stub carries the offset kept at index time.
func (b *raidPageBuilder) encodeFights(fs []model.Fight) []model.Fight {
	out := make([]model.Fight, len(fs))
	copy(out, fs)
	for i := range out {
		if len(out[i].Events) > 0 || b.offsetH == nil {
			continue
		}
		if h, ok := b.offsetH(i); ok {
			out[i].Events = []model.Event{{OffsetH: h}}
		}
	}
	return out
}
