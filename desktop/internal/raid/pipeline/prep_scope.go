package pipeline

import (
	"errors"
	"io"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/prepread"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// PrepScope is the prep excerpt's trusted scope (EXTRACTION-CONTRACT v1
// section 3.1): the find pass's index read of the same raw bytes (no
// scoring), one ExcerptRun per run with fights, each run's window exactly as
// Prep computes it from its fights and their first-event offsets, its
// roster as Prep collects it, and the logged names that map to two or more
// GUIDs in it. A raid run is declared when its night id is one of declared;
// every declared id must name exactly one raid run of this raw. source is
// the digest the declared runs carry (NightRef.Source), for the caller to
// bind to the queued upload. Any invalid offset or window is an error: no
// excerpt, never one from an estimated window.
func PrepScope(raw io.ReadSeeker, c cfg.Config, o Options, declared []string) ([]prepread.ExcerptRun, model.Source, error) {
	if len(declared) == 0 {
		return nil, model.Source{}, errors.New("prep scope requires a declared night")
	}
	if o.CheckLog != nil {
		if err := o.CheckLog(raw); err != nil {
			return nil, model.Source{}, err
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
		return nil, model.Source{}, fightTooLarge(err)
	}
	want := map[string]bool{}
	for _, id := range declared {
		want[id] = true
	}
	found := map[string]int{}
	var source model.Source
	out := []prepread.ExcerptRun{}
	for _, run := range read.Runs {
		if len(run.Fights) == 0 {
			continue
		}
		if len(run.Details) != len(run.Fights) {
			return nil, model.Source{}, errors.New("prep scope: fights without details")
		}
		details := run.Details
		first, last, err := prepWindow(run.Fights, func(i int) (int8, bool) { return details[i].OffsetH, true })
		if err != nil {
			return nil, model.Source{}, err
		}
		er := prepread.ExcerptRun{FirstS: first, LastS: last}
		guids := map[string]map[string]bool{}
		for _, f := range run.Fights {
			for _, p := range f.Players {
				er.Names = append(er.Names, p.Name)
				if guids[p.Name] == nil {
					guids[p.Name] = map[string]bool{}
				}
				guids[p.Name][p.ID] = true
			}
		}
		for _, f := range run.Fights {
			for _, p := range f.Players {
				if len(guids[p.Name]) > 1 {
					er.Refused = append(er.Refused, p.Name)
					guids[p.Name] = nil
				}
			}
		}
		if run.Kind == model.RunRaid {
			if id, ok := result.NightID(run.Kind, run.Fights); ok && want[id] {
				found[id]++
				if found[id] == 1 && len(found) == 1 {
					source = run.Source
				}
				if run.Source != source {
					return nil, model.Source{}, errors.New("prep scope: runs disagree on the source")
				}
				er.Declared = true
			}
		}
		out = append(out, er)
	}
	for id := range want {
		if found[id] != 1 {
			return nil, model.Source{}, errors.New("prep scope: a declared night is not one raid run of this log")
		}
	}
	return out, source, nil
}
