package raidworker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Analyze calls the unchanged decoder, segmenter, death/scoring engine and R10
// canonical writer. Prep evidence is absent, not invented or set to zero.
func analyzeLegacy(ctx context.Context, raw io.Reader, c cfg.Config) ([]Analysis, error) {
	p := c.Scoring.Fights
	params := fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, ReentryGapMs: p.ReentryGapMs, TankMinMeleeDamageShare: p.TankMinMeleeDamageShare, TankMinUnitHoldSwings: p.TankMinUnitHoldSwings, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, TankCapableClasses: c.TankCapableClasses(), HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind, DetailsFor: func(model.Fight) bool { return true }, BossUnits: func(id int64) []fights.CreatureSelector {
		rule, _ := c.Encounter(id)
		out := []fights.CreatureSelector{}
		for _, u := range rule.BossUnits {
			out = append(out, fights.CreatureSelector{ID: u.ID, Name: u.Name, Source: u.Source})
		}
		return out
	}}
	var report logfmt.ParseReport
	parsed, e := fights.Read(contextReader{ctx: ctx, r: raw}, func(r io.Reader, emit func(model.Event)) error {
		count := 0
		var n int64
		for event := range logfmt.Decode(r, &report) {
			if ctx.Err() != nil {
				return ErrBudget
			}
			count++
			n += event.Len
			if count > 32768 || n > 16<<20 {
				return ErrParseBudget
			}
			emit(event)
		}
		if ctx.Err() != nil {
			return ErrBudget
		}
		if report.ReadError != nil {
			return ErrTransfer
		}
		return nil
	}, params)
	if e != nil {
		return nil, e
	}
	var out []Analysis
	var previousEnd int64
	for _, run := range parsed.Runs {
		first, length := nightRange(run)
		start, end := previousEnd, first+length
		previousEnd = end
		if ctx.Err() != nil {
			return nil, ErrBudget
		}
		if run.Kind != model.RunRaid {
			continue
		}
		if len(run.Fights) > 400 || len(run.Roster) > 100 {
			return nil, ErrParseBudget
		}
		a := Analysis{NightID: run.NightID, RawHash: parsed.Source.SHA256, Advanced: run.Advanced, CoverageCount: int64(len(run.Roster))}
		a.offset, a.length, a.first = start, end-start, first
		var deaths []model.Death
		var wipes []model.Wipe
		var deathViews []pipeline.DeathView
		var avoid pipeline.AvoidTally
		for _, f := range run.Fights {
			if f.Boss && !f.Partial {
				a.Bosses++
			}
			d, w, _, err := death.Review(f, run.EndMs, c)
			if err != nil {
				return nil, ErrProtocol
			}
			deaths = append(deaths, d...)
			wipes = append(wipes, w...)
			if len(f.Players) > 0 { // as Analyze: a fight with no players adds no explain evidence
				deathViews = append(deathViews, pipeline.DeathRows(f, d, c)...)
				avoid.Add(f, c)
			}
		}
		if a.Bosses == 0 {
			continue
		}
		scores := score.Score(run.Fights, deaths, nil, c)
		if score.Validate(scores) != nil {
			return nil, ErrProtocol
		}
		for _, s := range scores {
			a.CoverageSum += int64(s.Coverage)
		}
		for _, f := range run.Fights {
			if !f.Boss || f.Partial {
				continue
			}
			safety := sha256.New()

			for _, event := range f.Events {
				if event.Kind != model.Damage && event.Kind != model.Heal && !event.IsDeath() {
					continue
				}
				event.TimeMs = 0
				event.OffsetH = 0
				event.Offset = 0
				event.Len = 0
				event.Line = 0
				b, err := json.Marshal(event)
				if err != nil {
					return nil, ErrProtocol
				}
				safety.Write(b)
				safety.Write([]byte{'\n'})

			}
			span := fightSpan{Safety: hex.EncodeToString(safety.Sum(nil)), ID: f.ID, Offset: f.Offset, Length: f.Len, Start: f.StartMs, End: f.EndMs, Zone: run.OffsetH, CoverageCount: int64(len(f.Players))}
			for _, ns := range scores {
				for _, fs := range ns.Fights {
					if fs.FightID == f.ID {
						span.CoverageSum += int64(fs.Coverage)
					}
				}
			}
			a.spans = append(a.spans, span)
		}
		loggers := []string{}
		if run.Logger.Name != "" {
			loggers = append(loggers, run.Logger.Name)
		}
		instance := model.Opt{}
		if run.InstanceID != 0 {
			instance = model.Some(run.InstanceID)
		}
		// explain and the breakdown come from the shared writer, as in Analyze and
		// the app (COMPILED 1.10.6 D6); the scores stay this oracle's own batch run.
		a.pullMs = cfg.UTCMs(run.FirstPull())
		dropped := score.NewNight(run.Kind, run.Fights, nil, c)
		for _, f := range run.Fights {
			dropped.Fight(f, deaths)
		}
		dropped.Result() // the advice asks this night for its costs
		explain, splits, err := pipeline.NightExplanations(run, scores, deathViews, avoid, dropped.Dropped(), c, result.BreakdownReady, dropped.Cost)
		if err != nil {
			return nil, ErrProtocol
		}
		a.Night, e = result.Encode(result.Input{Explain: explain, IncludeBreakdown: result.BreakdownReady, Breakdowns: splits, IncludeMana: result.ManaReaderReady, IncludeNightMode: result.NightModeReaderReady, NightMode: c.NightMode(), IncludeSpecs: result.SpecsReaderReady, IncludeCoverageDetail: result.CoverageDetailReady, IncludePartReasons: result.PartReasonsReady, Kind: run.Kind, ConfigVersion: c.Scoring.Version, Build: run.Build, InstanceName: run.InstanceName, InstanceID: instance, OffsetH: run.OffsetH, Partial: run.Partial, Fights: run.Fights, Roster: run.Roster, Loggers: loggers, Scores: scores, Deaths: deaths, Wipes: wipes, Source: parsed.Source})
		if e != nil {
			return nil, ErrProtocol
		}
		var h struct {
			ContentHash string `json:"contentHash"`
		}
		if json.Unmarshal(a.Night.Bytes, &h) != nil || !validHash(h.ContentHash) {
			return nil, ErrProtocol
		}
		a.Revision = h.ContentHash
		out = append(out, a)
	}
	return out, nil
}
