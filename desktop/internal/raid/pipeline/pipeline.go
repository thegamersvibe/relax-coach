// Package pipeline is the raid night and browse-pack builder: a combat log,
// prep-report bytes and a resolved rules config in; page models with the
// canonical night file bytes and the browse packs out. The desktop app and the
// raid worker call this same code.
package pipeline

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/compare"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Options carries what the caller composes and the pipeline does not decide
// itself. A zero Options builds with no pack extras, an empty engine label, no
// log-size check, no per-fight byte limit, no rules line and no officer
// comparison.
type Options struct {
	// Extras are the pack extras registered at composition time.
	Extras *browse.Registry
	// Engine is the engine version written into each browse pack.
	Engine string
	// CheckLog refuses a log before any of it is decoded (the caller's memory
	// budget). It must leave the read position where it was.
	CheckLog func(io.ReadSeeker) error
	// MaxFightBytes bounds one fight's log text (fights.Params.MaxFightBytes).
	MaxFightBytes int64
	// RulesLine is the page's refused-rules line for the config that scored.
	RulesLine func(cfg.Config) string
	// Comparison reads the officer prediction file chosen for one night.
	Comparison func(path string, scores []model.NightScore, run fights.Run, c cfg.Config) (compare.Report, error)
	// TempDir is where the browse-pack capture keeps each detailed fight until
	// the packs are written. Empty is the OS temp directory (the app).
	TempDir string
	// PackFormats are the browse pack formats built for a published raid run,
	// in order. Nil builds format 1 then format 2 (the app).
	PackFormats []int
}

// fightTooLarge words a read refused for a pull past MaxFightBytes; other
// errors pass through.
func fightTooLarge(err error) error {
	var large *fights.FightTooLargeError
	if errors.As(err, &large) {
		return fmt.Errorf("this combat log was not scored: the pull %s spans more than %d MiB of log, past what Relax reads for one fight without risking this PC's memory; the log is likely damaged or a fight never ended, so start a fresh combat log for the next night", fightLabel(large), large.Limit>>20)
	}
	return err
}

// The caller owns config deployment and file selection. All engine inputs here
// come from one file. No stored night, history, upload, or inferred defaults.
func ReadPages(raw io.ReadSeeker, save []byte, c cfg.Config, o Options) ([]Page, error) {
	return ReadPagesSelected(raw, save, c, o, "", -1)
}

// ReadPagesSelected reads the log twice (fights.Stream): an index pass,
// then a detail pass where each fight's deaths and scores are taken as soon as
// it ends and its events are dropped. Memory is bounded by the largest fight,
// not the night; the pages equal a one-pass read of every fight's events.
func ReadPagesSelected(raw io.ReadSeeker, save []byte, c cfg.Config, o Options, officerPath string, selected int, buildPacks ...bool) ([]Page, error) {
	if o.CheckLog != nil {
		if err := o.CheckLog(raw); err != nil {
			return nil, err
		}
	}
	params := FightParams(c)
	params.DetailsFor = func(model.Fight) bool { return true }
	params.MaxFightBytes = o.MaxFightBytes
	// The page builder's prep class, applied before roles and votes settle.
	params.PrepClassFor = runPrepClass(save, c)
	var parsed logfmt.ParseReport // Decode resets it; the detail pass leaves the final report
	builders := []*Builder{}
	defer func() {
		for _, b := range builders {
			b.pack.Close()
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
			builder := NewBuilder(*s.Run, func(i int) (int8, bool) { return details[i].OffsetH, true }, save, c, o)
			if len(buildPacks) > 0 && buildPacks[0] && s.Run.Kind == model.RunRaid {
				builder.pack = packCaptureIn(o.TempDir)
			}
			builders = append(builders, builder)
		}
		if s.RunIndex != len(builders)-1 {
			return errors.New("raid: fights arrived out of run order")
		}
		return builders[s.RunIndex].Fight(s.Fight, s.Run.EndMs)
	})
	if err != nil {
		return nil, fightTooLarge(err)
	}
	if len(builders) != len(result.Runs) {
		return nil, errors.New("raid: a run arrived without its fights")
	}
	pages := []Page{}
	for index, run := range result.Runs {
		prediction := ""
		if index == selected {
			prediction = officerPath
		}
		page, err := builders[index].Page(run, parsed, prediction)
		if err != nil {
			return nil, err
		}
		page.OutsideRuns = result.PlayerDeathsOutsideRuns
		page.MissingPulls = result.PlayerDeathsInRunsWithoutFight
		page.UnlistedInstancePulls = result.UnlistedInstancePulls
		page.Source = result.Source
		pages = append(pages, page)
	}
	return pages, nil
}

func fightLabel(e *fights.FightTooLargeError) string {
	at := time.UnixMilli(e.StartMs).UTC().Format("2 Jan 15:04")
	if e.Name == "" {
		return "starting " + at
	}
	return fmt.Sprintf("%q starting %s", e.Name, at)
}

// FightParams are the fights.Params the rules config gives one read. A unit
// is matched by id only: its name in the rules is a comment, and a log in
// another language has another name.
func FightParams(c cfg.Config) fights.Params {
	p := c.Scoring.Fights
	params := fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, ReentryGapMs: p.ReentryGapMs, TankMinMeleeDamageShare: p.TankMinMeleeDamageShare, TankMinUnitHoldSwings: p.TankMinUnitHoldSwings, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, TankCapableSpecs: c.TankCapableSpecs(), TankCapableClasses: c.TankCapableClasses(), PrimaryTankSpecs: c.PrimaryTankSpecs(), HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind, ClassSpell: c.ClassSpellLookup(), TalentNode: c.TalentLookup(), TalentMinPoints: c.TalentNodes.MinimumPoints, BossUnits: func(id int64) []fights.CreatureSelector {
		rule, _ := c.Encounter(id)
		out := []fights.CreatureSelector{}
		for _, u := range rule.BossUnits {
			out = append(out, fights.CreatureSelector{ID: u.ID, Source: u.Source})
		}
		return out
	}}
	params.MeleeUnits = func(id int64) []fights.CreatureSelector {
		rule, _ := c.Encounter(id)
		out := []fights.CreatureSelector{}
		for _, u := range rule.MeleeUnits {
			out = append(out, fights.CreatureSelector{ID: u.ID, Source: u.Source})
		}
		return out
	}
	params.ListedAdds = func(id int64) []fights.CreatureSelector {
		out := []fights.CreatureSelector{}
		for _, u := range c.OutputTargets(id).Units {
			out = append(out, fights.CreatureSelector{ID: u.ID, Source: u.Source})
		}
		return out
	}
	params.TankStanceMarkers, params.BearSpans = score.TankMarkers(c) // 1.9.11 R2
	params.PrepAuraCategories = c.PrepAuraCategories()
	params.Spirit = fights.SpiritRule{MaxMs: cfg.SpiritMaxMs, KillingHit: cfg.KillingHit, OpenKills: cfg.OpenKills}
	params.SpecFor = fights.TalentSpecFor(params)
	return params
}
