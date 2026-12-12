package main

import (
	"errors"
	"fmt"
	"io"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/compare"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// The night and pack builder lives in internal/raid/pipeline, shared with the
// raid worker. This file composes the app's options for it and keeps the
// package-main names its callers use.
type (
	raidPageModel     = pipeline.Page
	raidPlayerView    = pipeline.PlayerView
	raidFightView     = pipeline.FightView
	raidPartView      = pipeline.PartView
	raidMeasureView   = pipeline.MeasureView
	raidNightPartView = pipeline.NightPartView
	raidDeathView     = pipeline.DeathView
	raidWipeView      = pipeline.WipeView
	raidPrepResult    = pipeline.PrepResult
)

var (
	raidTenths         = pipeline.Tenths
	raidFightParams    = pipeline.FightParams
	raidPrep           = pipeline.Prep
	raidPrepClass      = pipeline.PrepClass
	raidDeathRows      = pipeline.DeathRows
	raidPlayerEvidence = pipeline.PlayerEvidence
	raidNightParts     = pipeline.NightParts
	newRaidPackCapture = pipeline.NewPackCapture
)

// Memory budget of a raid read: peak at most 1.5 GiB for any accepted log
// (TestRaidMemoryCeiling, 1 GiB in CI, 2 GiB checked by hand). Reads stream one fight at a time, so the peak is
// the largest fight (events, timelines and score views, about 12x its log
// text) plus the page rows the night keeps. Logs or fights past these limits
// are refused with a message instead of being read toward exhaustion.
var (
	// A real 40-player boss pull is a few MiB per minute and the largest real pull
	// seen is 4.1 MiB, so 24 MiB keeps a 6x margin. A dense pull of short rows at
	// this size is what TestRaidMemoryCeilingDensePull measures against the ceiling.
	raidMaxFightBytes int64 = 24 << 20
	// A real three-hour 40-player night is about 430 MB.
	raidMaxLogBytes int64 = 2 << 30
)

// raidPipelineOptions is the app's composition of the shared builder: its pack
// extras, engine version, memory limits, rules line and officer comparison.
// Read at each call, so a limit or registry swapped by a test applies.
func raidPipelineOptions() pipeline.Options {
	return pipeline.Options{
		Extras:        &raidBrowseExtras,
		Engine:        Version,
		CheckLog:      raidCheckLogSize,
		MaxFightBytes: raidMaxFightBytes,
		RulesLine: func(c cfg.Config) string {
			return pageRulesLine(rulesRefusedLine(startupRulesStatus, c.RulesSource()))
		},
		Comparison: raidComparisonFile,
	}
}

// The caller owns config deployment and file selection. All engine inputs here
// come from one file. No stored night, history, upload, or inferred defaults.
func readRaidPages(raw io.ReadSeeker, save []byte, c cfg.Config) ([]raidPageModel, error) {
	return pipeline.ReadPages(raw, save, c, raidPipelineOptions())
}

func readRaidPagesSelected(raw io.ReadSeeker, save []byte, c cfg.Config, officerPath string, selected int, buildPacks ...bool) ([]raidPageModel, error) {
	return pipeline.ReadPagesSelected(raw, save, c, raidPipelineOptions(), officerPath, selected, buildPacks...)
}

func buildRaidPage(run fights.Run, parsed logfmt.ParseReport, save []byte, c cfg.Config) (raidPageModel, error) {
	return pipeline.BuildPage(run, parsed, save, c, raidPipelineOptions())
}

func buildRaidPageWithOfficer(run fights.Run, parsed logfmt.ParseReport, save []byte, c cfg.Config, officerPath string) (raidPageModel, error) {
	return pipeline.BuildPageWithOfficer(run, parsed, save, c, raidPipelineOptions(), officerPath)
}

func newRaidPageBuilder(run fights.Run, offsetH func(int) (int8, bool), save []byte, c cfg.Config) *pipeline.Builder {
	return pipeline.NewBuilder(run, offsetH, save, c, raidPipelineOptions())
}

// raidCheckLogSize refuses a log too large to read within the memory budget,
// before any of it is decoded. The position is left where it was.
func raidCheckLogSize(raw io.ReadSeeker) error {
	at, err := raw.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	end, err := raw.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if _, err := raw.Seek(at, io.SeekStart); err != nil {
		return err
	}
	if size := end - at; size > raidMaxLogBytes {
		return fmt.Errorf("this combat log was not scored: it is %.1f GiB and Relax reads logs of up to %d GiB to stay within this PC's memory; move the old WoWCombatLog file out of WoW's Logs folder (keep a copy if you need it) and log the next night into a fresh file", float64(size)/(1<<30), raidMaxLogBytes>>30)
	}
	return nil
}

// Always reads this exact chosen path again. Neither path nor prediction is
// retained by App, written into SavedVariables, or stored in a night file.
func raidComparisonFile(path string, scores []model.NightScore, run fights.Run, c cfg.Config) (compare.Report, error) {
	if path == "" {
		return compare.Report{}, errors.New("choose an officer file path")
	}
	file, err := openRaidLog("", path)
	if err != nil {
		return compare.Report{}, err
	}
	defer file.Close()
	const maxBytes = 64 << 10
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return compare.Report{}, err
	}
	if len(data) > maxBytes {
		return compare.Report{}, errors.New("officer file exceeds input budget")
	}
	officer, err := compare.ParseOfficer(data)
	if err != nil {
		return compare.Report{}, err
	}
	return compare.Compare(scores, run.Roster, c, officer, run.Kind, run.Fights)
}
