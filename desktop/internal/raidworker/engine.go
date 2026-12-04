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
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// The baseline engine retains detailed events until scoring. Until the reviewed
// streamed-scoring API lands, refuse rather than pretending a reader alone
// bounds retained memory. No engine package or admission policy is changed.
const maxDecodedEvents = 32768
const maxDecodedBytes int64 = 16 << 20

type Analysis struct {
	spans                              []fightSpan
	NightID, RawHash, Revision         string
	Bosses, CoverageSum, CoverageCount int64
	Advanced                           bool
	Night                              result.File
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
	return r.r.Read(p)
}

// Analyze calls the unchanged decoder, segmenter, death/scoring engine and R10
// canonical writer. Prep evidence is absent, not invented or set to zero.
func Analyze(ctx context.Context, raw io.Reader, c cfg.Config) ([]Analysis, error) {
	p := c.Scoring.Fights
	params := fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, ReentryGapMs: p.ReentryGapMs, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind, DetailsFor: func(model.Fight) bool { return true }, BossUnits: func(id int64) []fights.CreatureSelector {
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
			if count > maxDecodedEvents || n > maxDecodedBytes {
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
	for _, run := range parsed.Runs {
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
		var deaths []model.Death
		var wipes []model.Wipe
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
			critical := map[[32]byte]int{}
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
				critical[sha256.Sum256(b)]++
			}
			span := fightSpan{Critical: critical, Safety: hex.EncodeToString(safety.Sum(nil)), ID: f.ID, Offset: f.Offset, Length: f.Len, Start: f.StartMs, End: f.EndMs, Zone: run.OffsetH, CoverageCount: int64(len(f.Players))}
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
		a.Night, e = result.Encode(result.Input{Kind: run.Kind, ConfigVersion: c.Scoring.Version, Build: run.Build, InstanceName: run.InstanceName, InstanceID: instance, OffsetH: run.OffsetH, Partial: run.Partial, Fights: run.Fights, Roster: run.Roster, Loggers: loggers, Scores: scores, Deaths: deaths, Wipes: wipes, Source: parsed.Source})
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
