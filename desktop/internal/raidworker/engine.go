package raidworker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"unsafe"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

type Analysis struct {
	spans                              []fightSpan
	offset, length                     int64 // previous run's end through this run's last consumed line
	first                              int64 // this run's first fight line (nightRange)
	NightID, RawHash, Revision         string
	Bosses, CoverageSum, CoverageCount int64
	Advanced                           bool
	// Ambiguous: the run's clock cannot be trusted (fights.Run
	// AmbiguousClock), which the app pipeline refuses. Only buildNight's
	// source loop sees such a run (to refuse the job); every other reader
	// gets unambiguous(runs) and never sees it.
	Ambiguous bool
	Night     result.File
}

// unambiguous drops the runs with an ambiguous clock, as before they were
// kept: every analysis reader except buildNight's source loop.
func unambiguous(runs []Analysis) []Analysis {
	out := runs[:0:0]
	for _, a := range runs {
		if !a.Ambiguous {
			out = append(out, a)
		}
	}
	return out
}

func (a Analysis) matches(id string) bool { return a.Advanced && a.Bosses > 0 && a.NightID == id }
func (a Analysis) better(b Analysis) bool {
	if a.Bosses != b.Bosses {
		return a.Bosses > b.Bosses
	}
	x, y := a.CoverageSum*max(b.CoverageCount, 1), b.CoverageSum*max(a.CoverageCount, 1)
	if x != y {
		return x > y
	}
	return a.RawHash < b.RawHash
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if r.ctx.Err() != nil {
		return 0, ErrBudget
	}
	if e := checkMemory(r.ctx); e != nil {
		return 0, e
	}
	return r.r.Read(p)
}

type runProjection struct {
	avoid      pipeline.AvoidTally
	deathViews []pipeline.DeathView
	night      *score.Night
	deaths     []model.Death
	wipes      []model.Wipe
	spans      []fightSpan
}

// Analyze uses PR79's two-pass fights.Stream and exact score.Night accumulator.
// Only the active pull has events. Source files, not event arrays, are replayed.
// Runs with an ambiguous clock are left out, as the pipeline refuses them.
func Analyze(ctx context.Context, raw io.Reader, c cfg.Config) ([]Analysis, error) {
	runs, e := analyze(ctx, raw, c, defaultMemoryBytes)
	if e != nil {
		return nil, e
	}
	return unambiguous(runs), nil
}
func analyze(ctx context.Context, raw io.Reader, c cfg.Config, ceiling int64) ([]Analysis, error) {
	ctx, m := withMemory(ctx, ceiling)
	if e := m.check(0); e != nil {
		return nil, e
	}
	seeker, ok := raw.(io.ReadSeeker)
	if !ok {
		f, e := os.CreateTemp("", "raid-worker-raw-")
		if e != nil {
			return nil, ErrLocal
		}
		defer os.Remove(f.Name())
		defer f.Close()
		n, e := io.Copy(f, io.LimitReader(contextReader{ctx, raw}, maxRawBytes+1))
		if e != nil {
			return nil, e
		}
		if n > maxRawBytes {
			return nil, ErrParseBudget
		}
		if _, e = f.Seek(0, 0); e != nil {
			return nil, ErrLocal
		}
		seeker = f
	}
	p := c.Scoring.Fights
	params := fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, ReentryGapMs: p.ReentryGapMs, TankMinMeleeDamageShare: p.TankMinMeleeDamageShare, TankMinUnitHoldSwings: p.TankMinUnitHoldSwings, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, TankCapableSpecs: c.TankCapableSpecs(), TankCapableClasses: c.TankCapableClasses(), PrimaryTankSpecs: c.PrimaryTankSpecs(), HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind, ClassSpell: c.ClassSpellLookup(), TalentNode: c.TalentLookup(), TalentMinPoints: c.TalentNodes.MinimumPoints,
		// A per-pull limit, not a whole-night byte/event cap. Leave room for copies
		// used by timelines, death review and scoring inside the synchronous engine.
		MaxFightBytes: memoryBytes(ceiling) / 32,
		DetailsFor: func(f model.Fight) bool {
			return m.check(uint64(len(f.Events))*uint64(unsafe.Sizeof(model.Event{}))*8) == nil
		},
		BossUnits: func(id int64) []fights.CreatureSelector {
			rule, _ := c.Encounter(id)
			out := []fights.CreatureSelector{}
			for _, u := range rule.BossUnits {
				out = append(out, fights.CreatureSelector{ID: u.ID, Name: u.Name, Source: u.Source})
			}
			return out
		},
	}
	params.TankStanceMarkers, params.BearSpans = score.TankMarkers(c) // 1.9.11 R2
	params.PrepAuraCategories = c.PrepAuraCategories()
	params.SpecFor = fights.TalentSpecFor(params)
	projections := map[int]*runProjection{}
	parsed, e := fights.Stream(seeker, func(r io.Reader, emit func(model.Event)) error {
		var report logfmt.ParseReport
		for event := range logfmt.Decode(contextReader{ctx, r}, &report) {
			if ctx.Err() != nil {
				return ErrBudget
			}
			if m.err != nil {
				return m.err
			}
			emit(event)
		}
		if ctx.Err() != nil {
			return ErrBudget
		}
		if m.err != nil {
			return m.err
		}
		if report.ReadError != nil {
			return ErrTransfer
		}
		return nil
	}, params, func(s fights.StreamedFight) error {
		if ctx.Err() != nil {
			return ErrBudget
		}
		if e := m.check(0); e != nil {
			return e
		}
		if s.RunIndex >= 100 || len(s.Run.Fights) > 400 || len(s.Run.Roster) > 100 {
			return ErrParseBudget
		}
		if s.Run.Kind != model.RunRaid {
			return nil
		}
		v := projections[s.RunIndex]
		if v == nil {
			v = &runProjection{night: score.NewNight(s.Run.Kind, s.Run.Fights, nil, c)}
			v.night.IncludeAbsorbEvidence(score.AbsorbsReaderReady)
			v.night.IncludeWarcraftLogsBaseline(score.WarcraftLogsReaderReady)
			v.night.IncludeMeleeCells(score.MeleeCellsReady)
			projections[s.RunIndex] = v
		}
		f := s.Fight
		if len(f.Players) == 0 {
			return nil
		}
		d, w, _, err := death.Review(f, s.Run.EndMs, c)
		if err != nil {
			return ErrProtocol
		}
		v.deathViews = append(v.deathViews, pipeline.DeathRows(f, d, c)...)
		v.avoid.Add(f, c)
		v.deaths = append(v.deaths, d...)
		v.wipes = append(v.wipes, w...)
		v.night.Fight(f, d)
		if f.Boss && !f.Partial {
			safety := sha256.New()
			for _, event := range f.Events {
				if b := criticalBytes(event); b != nil {
					safety.Write(b)
					safety.Write([]byte{'\n'})
				}
			}
			v.spans = append(v.spans, fightSpan{Safety: hex.EncodeToString(safety.Sum(nil)), ID: f.ID, Offset: f.Offset, Length: f.Len, Start: f.StartMs, End: f.EndMs, Zone: s.Run.OffsetH, CoverageCount: int64(len(f.Players))})
		}
		return m.check(0)
	})
	if m.err != nil {
		return nil, m.err
	}
	if e != nil {
		var large *fights.FightTooLargeError
		if errors.As(e, &large) {
			return nil, ErrMemory
		}
		return nil, e
	}
	if len(parsed.Runs) > 100 {
		return nil, ErrParseBudget
	}
	var out []Analysis
	var previousEnd int64
	for i, run := range parsed.Runs {
		first, length := nightRange(run)
		start, end := previousEnd, first+length
		previousEnd = end
		if ctx.Err() != nil {
			return nil, ErrBudget
		}
		if e = m.check(0); e != nil {
			return nil, e
		}
		v := projections[i]
		if v == nil || len(v.spans) == 0 {
			continue
		}
		// An ambiguous clock is kept, marked, so a merge can refuse the
		// night it names instead of dropping the source (the pipeline
		// refuses it too).
		a := Analysis{RawHash: parsed.Source.SHA256, Advanced: run.Advanced, Ambiguous: run.AmbiguousClock, Bosses: int64(len(v.spans)), spans: v.spans}
		// The gap belongs to the later run, including its zone-in and prelude.
		a.offset, a.length, a.first = start, end-start, first
		scores := v.night.Result()
		if score.Validate(scores) != nil {
			return nil, ErrProtocol
		}
		for _, ns := range scores {
			a.CoverageSum += int64(ns.Coverage)
			for _, fs := range ns.Fights {
				for j := range a.spans {
					if a.spans[j].ID == fs.FightID {
						a.spans[j].CoverageSum += int64(fs.Coverage)
					}
				}
			}
		}
		// R10 reads only the first event's offset; keep that scalar, not the event.
		for j := range run.Fights {
			run.Fights[j].Events = []model.Event{{OffsetH: run.Details[j].OffsetH}}
		}
		loggers := []string{}
		if run.Logger.Name != "" {
			loggers = append(loggers, run.Logger.Name)
		}
		instance := model.Opt{}
		if run.InstanceID != 0 {
			instance = model.Some(run.InstanceID)
		}
		explain, splits, err := pipeline.NightExplanations(run, scores, v.deathViews, v.avoid, v.night.Dropped(), c, result.BreakdownReady)
		if err != nil {
			return nil, ErrProtocol
		}
		a.Night, e = result.Encode(result.Input{Explain: explain, IncludeBreakdown: result.BreakdownReady, Breakdowns: splits, IncludeMana: result.ManaReaderReady, IncludeNightMode: result.NightModeReaderReady, IncludeSpecs: result.SpecsReaderReady, IncludeCoverageDetail: result.CoverageDetailReady, IncludePartReasons: result.PartReasonsReady, Kind: run.Kind, ConfigVersion: c.ConfigVersion(), NightMode: c.NightMode(), Build: run.Build, InstanceName: run.InstanceName, InstanceID: instance, OffsetH: run.OffsetH, Partial: run.Partial, Fights: run.Fights, Roster: run.Roster, Loggers: loggers, Scores: scores, Deaths: v.deaths, Wipes: v.wipes, Source: parsed.Source})
		if e != nil {
			return nil, ErrProtocol
		}
		var h struct {
			ContentHash string                     `json:"contentHash"`
			NightID     string                     `json:"nightId"`
			Players     map[string]json.RawMessage `json:"players"`
		}
		if json.Unmarshal(a.Night.Bytes, &h) != nil || !validHash(h.ContentHash) || !validHash(h.NightID) {
			return nil, ErrProtocol
		}
		a.Revision, a.NightID = h.ContentHash, h.NightID
		a.CoverageCount = int64(len(h.Players))
		out = append(out, a)
	}
	if e = m.check(0); e != nil {
		return nil, e
	}
	return out, nil
}

func criticalBytes(event model.Event) []byte {
	if event.Kind != model.Damage && event.Kind != model.Heal && !event.IsDeath() {
		return nil
	}
	event.TimeMs = 0
	event.OffsetH = 0
	event.Offset = 0
	event.Len = 0
	event.Line = 0
	b, _ := json.Marshal(event) // Event has no unsupported JSON values.
	return b
}
