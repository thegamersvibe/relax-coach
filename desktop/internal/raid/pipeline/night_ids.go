package pipeline

import (
	"io"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// NightRef names one raid night a log holds, as its night file would: the
// nightId, the run's logger (empty when none was identified), the first kept
// fight's start and the whole log's source digest. RunStartMs is the run's
// start, which the page date shows. Refused is the night file's own refusal
// of the night when the find pass can tell without scoring, else empty.
type NightRef struct {
	ID         string
	Logger     string
	StartMs    int64
	Source     model.Source
	RunStartMs int64
	Refused    string
}

// NightIDs is the find pass: fights.Stream with the scoring path's
// FightParams and no fight selected for detail (no scoring, deaths, packs or
// night files) and, per raid run with at least one complete boss pull
// the night file keeps, the id result.NightID gives, which is the id
// result.Encode writes. A log with no raid night returns an empty list. It
// keeps the scoring read's limits from o (CheckLog, MaxFightBytes), so it
// refuses with the same message a log the scoring read refuses for size.
func NightIDs(raw io.ReadSeeker, c cfg.Config, o Options) ([]NightRef, error) {
	if o.CheckLog != nil {
		if err := o.CheckLog(raw); err != nil {
			return nil, err
		}
	}
	var parsed logfmt.ParseReport
	params := FightParams(c)
	params.DetailsFor = func(model.Fight) bool { return false }
	params.MaxFightBytes = o.MaxFightBytes
	read, err := fights.Stream(raw, func(r io.Reader, emit func(model.Event)) error {
		for e := range logfmt.Decode(r, &parsed) {
			emit(e)
		}
		return parsed.ReadError
	}, params, func(fights.StreamedFight) error { return nil })
	if err != nil {
		return nil, fightTooLarge(err)
	}
	out := []NightRef{}
	for _, run := range read.Runs {
		if run.Kind != model.RunRaid {
			continue
		}
		id, ok := result.NightID(run.Kind, run.Fights)
		if !ok {
			continue
		}
		ref := NightRef{ID: id, Logger: run.Logger.Name, StartMs: firstKeptStart(run.Fights), Source: run.Source, RunStartMs: run.StartMs}
		// The night file's score-free check on the same run (#163 c): a night
		// it refuses is never written by the app nor published by the worker.
		if err := result.ValidateFrame(result.Input{Kind: run.Kind, ConfigVersion: c.ConfigVersion(), Fights: run.Fights, Roster: run.Roster}); err != nil {
			ref.Refused = err.Error()
		}
		out = append(out, ref)
	}
	return out, nil
}

// firstKeptStart is the night file's start.timeMs: the earliest raid fight
// with players.
func firstKeptStart(fs []model.Fight) int64 {
	start, seen := int64(0), false
	for _, f := range fs {
		if len(f.Players) > 0 && (!seen || f.StartMs < start) {
			start, seen = f.StartMs, true
		}
	}
	return start
}
