package main

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/compare"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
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

// The caller owns config deployment and file selection. All engine inputs here
// come from one file. No stored night, history, upload, or inferred defaults.
func readRaidPages(raw io.ReadSeeker, save []byte, c cfg.Config) ([]raidPageModel, error) {
	return readRaidPagesSelected(raw, save, c, "", -1)
}

// readRaidPagesSelected reads the log twice (fights.Stream): an index pass,
// then a detail pass where each fight's deaths and scores are taken as soon as
// it ends and its events are dropped. Memory is bounded by the largest fight,
// not the night; the pages equal a one-pass read of every fight's events.
func readRaidPagesSelected(raw io.ReadSeeker, save []byte, c cfg.Config, officerPath string, selected int, buildPacks ...bool) ([]raidPageModel, error) {
	if err := raidCheckLogSize(raw); err != nil {
		return nil, err
	}
	params := raidFightParams(c)
	params.DetailsFor = func(model.Fight) bool { return true }
	params.MaxFightBytes = raidMaxFightBytes
	// The page builder's prep class, applied before roles and votes settle.
	params.PrepClassFor = raidRunPrepClass(save, c)
	var parsed logfmt.ParseReport // Decode resets it; the detail pass leaves the final report
	builders := []*raidPageBuilder{}
	defer func() {
		for _, b := range builders {
			b.pack.close()
		}
	}()
	result, err := fights.Stream(raw, func(r io.Reader, emit func(model.Event)) error {
		for e := range logfmt.Decode(r, &parsed) {
			emit(e)
		}
		return parsed.ReadError
	}, params, func(s fights.StreamedFight) error {
		if s.RunIndex == len(builders) {
			if s.RunIndex > 0 {
				// Report a finished run's prep error before reading the next run's
				// deaths, in the order a one-pass read reported them.
				if err := builders[s.RunIndex-1].prepErr; err != nil {
					return err
				}
			}
			details := s.Run.Details
			builder := newRaidPageBuilder(*s.Run, func(i int) (int8, bool) { return details[i].OffsetH, true }, save, c)
			if len(buildPacks) > 0 && buildPacks[0] && s.Run.Kind == model.RunRaid {
				builder.pack = newRaidPackCapture()
			}
			builders = append(builders, builder)
		}
		if s.RunIndex != len(builders)-1 {
			return errors.New("raid: fights arrived out of run order")
		}
		return builders[s.RunIndex].fight(s.Fight, s.Run.EndMs)
	})
	var large *fights.FightTooLargeError
	if errors.As(err, &large) {
		return nil, fmt.Errorf("this combat log was not scored: the pull %s spans more than %d MiB of log, past what Relax reads for one fight without risking this PC's memory; the log is likely damaged or a fight never ended, so start a fresh combat log for the next night", raidFightLabel(large), large.Limit>>20)
	}
	if err != nil {
		return nil, err
	}
	if len(builders) != len(result.Runs) {
		return nil, errors.New("raid: a run arrived without its fights")
	}
	pages := []raidPageModel{}
	for index, run := range result.Runs {
		prediction := ""
		if index == selected {
			prediction = officerPath
		}
		page, err := builders[index].page(run, parsed, prediction)
		if err != nil {
			return nil, err
		}
		page.OutsideRuns = result.PlayerDeathsOutsideRuns
		page.MissingPulls = result.PlayerDeathsInRunsWithoutFight
		pages = append(pages, page)
	}
	return pages, nil
}

func raidFightLabel(e *fights.FightTooLargeError) string {
	at := time.UnixMilli(e.StartMs).UTC().Format("2 Jan 15:04")
	if e.Name == "" {
		return "starting " + at
	}
	return fmt.Sprintf("%q starting %s", e.Name, at)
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

func raidFightParams(c cfg.Config) fights.Params {
	p := c.Scoring.Fights
	params := fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, ReentryGapMs: p.ReentryGapMs, TankMinMeleeDamageShare: p.TankMinMeleeDamageShare, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, TankCapableSpecs: c.TankCapableSpecs(), TankCapableClasses: c.TankCapableClasses(), PrimaryTankSpecs: c.PrimaryTankSpecs(), HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind, ClassSpell: c.ClassSpellLookup(), TalentNode: c.TalentLookup(), TalentMinPoints: c.TalentNodes.MinimumPoints, BossUnits: func(id int64) []fights.CreatureSelector {
		rule, _ := c.Encounter(id)
		out := []fights.CreatureSelector{}
		for _, u := range rule.BossUnits {
			out = append(out, fights.CreatureSelector{ID: u.ID, Name: u.Name, Source: u.Source})
		}
		return out
	}}
	params.SpecFor = fights.TalentSpecFor(params)
	return params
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
	return compare.Compare(scores, run.Roster, c, officer, run.Fights)
}
